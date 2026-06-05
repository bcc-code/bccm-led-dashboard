import time
import board
import terminalio
import displayio
from secrets import secrets ## Needed for WIFI
from adafruit_bitmap_font import bitmap_font
from displayio import Bitmap

from adafruit_matrixportal.matrixportal import MatrixPortal
from adafruit_display_text import label

from adafruit_progressbar.horizontalprogressbar import (
    HorizontalProgressBar,
    HorizontalFillDirection,
)
from adafruit_progressbar.verticalprogressbar import (
    VerticalProgressBar,
    VerticalFillDirection,
)

from adafruit_display_shapes.sparkline import Sparkline
from adafruit_display_shapes.rect import Rect


FONT="/CuteCubes-6px.bdf"
font = bitmap_font.load_font(FONT, Bitmap)

# --- Display setup ---
matrixportal = MatrixPortal(status_neopixel=board.NEOPIXEL, debug=True)
net = matrixportal.network

group = displayio.Group()
matrixportal.graphics.display.show(group)

l = label.Label(font, text="200")
l.x = 2
l.y = 3
l.color = 0x00FF00
group.insert(0, l)

l = label.Label(font, text="401")
l.x = 2
l.y = 9
l.color = 0xFFFF3B
group.insert(0, l)

l = label.Label(font, text="500")
l.x = 2
l.y = 15
l.color = 0xFF0000
group.insert(0, l)

bar200 = HorizontalProgressBar(
    (16, 0),
    (48, 5),
    0,
    48,
    value=48,
    bar_color=0x0B450B,
    fill_color=0x00000,
    outline_color=0x004140,
    border_thickness=1,
    margin_size=0,
)
bar4xx = HorizontalProgressBar(
    (16, 6),
    (48, 5),
    0,
    48,
    value=48,
    bar_color=0xFFFF3B,
    fill_color=0x00000,
    outline_color=0x004140,
    border_thickness=1,
    margin_size=0,
)

bar500 = HorizontalProgressBar(
    (16, 12),
    (48, 5),
    0,
    48,
    value=48,
    bar_color=0xFF0000,
    fill_color=0x00000,
    outline_color=0x004140,
    border_thickness=1,
    margin_size=0,
)

group.insert(0, bar200)
group.insert(1, bar4xx)
group.insert(2, bar500)

sparkline1 = Sparkline(
    width=64, height=24, max_items=64, y_min=0, y_max=40, x=0, y=32-24
)

for x in range(40):
    sparkline1.add_value(0)

group.insert(3, sparkline1)

maxBar = 48

while True:
    res = net.fetch(secrets['stats_url'])
    j = res.json()
    print(j)

    total4xx = 0
    total2xx = 0
    total5xx = 0

    for key in j:
        if key[0] == '2':
            total2xx += j[key]
        elif key[0] == '4':
            total4xx += j[key]
        elif key[0] == '5':
            total5xx += j[key]
        else:
            print("Unknown key: " + key)

    bar200.value = min(round(total2xx), maxBar)
    bar500.value = min(round(total5xx), maxBar)
    bar4xx.value = min(round(total4xx), maxBar)

    sparkline1.add_value(min(round(total2xx+total5xx+total4xx), maxBar))
    time.sleep(15)
