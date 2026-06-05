import time
import board
import busio
import digitalio
import displayio
import framebufferio
import rgbmatrix

import adafruit_connection_manager
import adafruit_requests
from adafruit_esp32spi import adafruit_esp32spi

from secrets import secrets


# The Build Graph API (see api/) does all the Semaphore CI talking and parsing and
# hands us a tiny payload: a single line of NUM_COLS*NUM_DOTS palette-index digits
# ('0'-'7'), column-major, so char at index c*NUM_DOTS + r is column c, dot r.
GRID_URL = secrets["dash_api"] + "/grid"

REFRESH_S = 60

NUM_COLS = 8
NUM_DOTS = 16
COL_W = 8
DOT_W = 6
DOT_H = 2
PAD_X = 1

IDX_DIM = 0

PALETTE_COLORS = [
    0x000000,  # DIM (LEDs off)
    0x00FF00,  # PASSED
    0xFF0000,  # FAILED
    0x808080,  # STOPPED
    0x606060,  # CANCELED
    0xFFFF3B,  # RUNNING
    0x3B3BFF,  # PENDING / QUEUING
    0xFF8000,  # STOPPING
]


displayio.release_displays()

matrix = rgbmatrix.RGBMatrix(
    width=64,
    height=32,
    bit_depth=3,
    rgb_pins=[
        board.MTX_R1, board.MTX_G1, board.MTX_B1,
        board.MTX_R2, board.MTX_G2, board.MTX_B2,
    ],
    addr_pins=[board.MTX_ADDRA, board.MTX_ADDRB, board.MTX_ADDRC, board.MTX_ADDRD],
    clock_pin=board.MTX_CLK,
    latch_pin=board.MTX_LAT,
    output_enable_pin=board.MTX_OE,
)
display = framebufferio.FramebufferDisplay(matrix)

palette = displayio.Palette(len(PALETTE_COLORS))
for i, c in enumerate(PALETTE_COLORS):
    palette[i] = c

bitmap = displayio.Bitmap(64, 32, len(PALETTE_COLORS))
bitmap.fill(IDX_DIM)

group = displayio.Group()
group.append(displayio.TileGrid(bitmap, pixel_shader=palette))
display.root_group = group


def paint_dot(col, row, idx):
    x0 = col * COL_W + PAD_X
    y0 = row * DOT_H
    for dy in range(DOT_H):
        for dx in range(DOT_W):
            bitmap[x0 + dx, y0 + dy] = idx


spi = busio.SPI(board.SCK, board.MOSI, board.MISO)
esp = adafruit_esp32spi.ESP_SPIcontrol(
    spi,
    digitalio.DigitalInOut(board.ESP_CS),
    digitalio.DigitalInOut(board.ESP_BUSY),
    digitalio.DigitalInOut(board.ESP_RESET),
)

print("Connecting to", secrets["ssid"])
while not esp.is_connected:
    try:
        esp.connect_AP(secrets["ssid"], secrets["password"])
    except Exception as e:
        print("wifi:", e, "— retrying")
        time.sleep(2)
print("connected, ip:", esp.pretty_ip(esp.ip_address))

esp.set_dns_config("8.8.8.8", "8.8.4.4")  # guest WiFi hands out an unusable resolver

pool = adafruit_connection_manager.get_radio_socketpool(esp)
ssl_context = adafruit_connection_manager.get_radio_ssl_context(esp)
session = adafruit_requests.Session(pool, ssl_context)


def fetch_grid():
    last = None
    for _ in range(3):
        try:
            res = session.get(GRID_URL)
            try:
                return res.text
            finally:
                res.close()
        except Exception as e:
            last = e
            time.sleep(2)
    raise last


while True:
    try:
        grid = fetch_grid()
        for c in range(NUM_COLS):
            for r in range(NUM_DOTS):
                i = c * NUM_DOTS + r
                if i < len(grid):
                    paint_dot(c, r, int(grid[i]))
                else:
                    paint_dot(c, r, IDX_DIM)
    except Exception as e:
        print("err:", e)  # keep the last good frame on failure

    time.sleep(REFRESH_S)
