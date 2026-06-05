# Build Graph API

A small Go service that polls [Semaphore CI](https://semaphoreci.com) and serves a
compact grid the Build Graph LED dashboard can paint directly. It exists so the
MatrixPortal device no longer has to hold the CI token, do TLS to the internet, or
parse large JSON in its tiny RAM — it just fetches ~128 bytes and lights up LEDs.

## Run

```sh
cd api
SEMAPHORE_TOKEN=<token> go run .
# or
go run . -token <token> -addr :8080
```

Runs on the same LAN as the device; point the device at `http://<this-box-ip>:8080`.

## Configuration

Flags (with env fallbacks). Token is required.

| Flag             | Env                | Default     | Meaning                                   |
| ---------------- | ------------------ | ----------- | ----------------------------------------- |
| `-token`         | `SEMAPHORE_TOKEN`  | —           | Semaphore API token (required)            |
| `-org`           | `SEMAPHORE_ORG`    | `bccmedia`  | Semaphore organization                    |
| `-addr`          | `ADDR` / `PORT`    | `:8080`     | HTTP listen address (`PORT` → `:<port>`)  |
| `-cols`          | `COLS`             | `8`         | Projects / grid columns                   |
| `-dots`          | `DOTS`             | `16`        | Pipelines / dots per column               |
| `-window`        | `WINDOW`           | `7`         | Only consider pipelines newer than N days |
| `-refresh`       | `REFRESH`          | `60`        | Seconds between grid refreshes            |
| `-projects-ttl`  | `PROJECTS_TTL`     | `600`       | Seconds between project-list refreshes    |

## Endpoints

- `GET /grid` → `text/plain`. A single line of `cols*dots` (default 128) palette-index
  digits `0`–`7`. **Column-major:** the char at index `c*dots + r` is column `c`, dot
  `r`. Missing dots are padded with `0` (DIM). Returns `503` until the first successful
  refresh.
- `GET /healthz` → `200 ok`.

### Palette indices

The device owns the actual colors (`PALETTE_COLORS` in `code.py`); this service only
emits indices:

| Idx | Meaning            |
| --- | ------------------ |
| 0   | DIM / none         |
| 1   | PASSED             |
| 2   | FAILED             |
| 3   | STOPPED            |
| 4   | CANCELED           |
| 5   | RUNNING            |
| 6   | PENDING / QUEUING  |
| 7   | STOPPING           |
