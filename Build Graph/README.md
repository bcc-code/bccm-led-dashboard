# Build Graph

An LED dashboard that shows recent Semaphore CI pipeline status as a grid of dots on
an Adafruit MatrixPortal (64×32 RGB matrix). Split into two parts:

- **`device/`** — the CircuitPython client that runs on the MatrixPortal. **Copy the
  entire contents of this folder to the root of the `CIRCUITPY` drive.** It just
  fetches a tiny grid string from the API and paints it. Set `dash_api` in
  `device/secrets.py` to the LAN address of the box running the API.

- **`api/`** — a small Go service that polls Semaphore CI, holds the API token, does
  all the parsing, and serves the compact grid the device paints. Run it on a box on
  the same LAN as the device. See `api/README.md`.

```
device/        -> copy contents to CIRCUITPY root
  code.py
  secrets.py
  settings.toml
  lib/
  *.bdf
api/           -> Go service on the LAN
```
