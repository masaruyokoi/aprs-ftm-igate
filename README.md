# aprs-ftm-igate

A lightweight, containerized APRS Receive-Only (RX-Only) iGate written in Go for **Yaesu FTM-series transceivers** (FTM-100D, FTM-200D, FTM-300D, FTM-400XD, etc.).

This daemon reads decoded APRS packet strings output from the transceiver's 10-pin Mini-DIN `DATA` port (`COM PORT OUTPUT = PACKET`), normalizes them into standard **TNC2 format** with the `qAR` q-Construct, and forwards them to **APRS-IS** over TCP.

---

## Features

- **Hardware TNC Offloading:** Uses the FTM transceiver's built-in APRS modem for RF reception and standalone beacon transmission—no audio interface or software TNC (such as Direwolf) required.
- **TNC2 Normalization & Loop Prevention:** Parses Yaesu's multi-line serial `PACKET` output, filters out already-gated (`TCPIP` / `qA*`) frames, and appends `,qAR,<APRS_CALLSIGN>`.
- **Auto-Reconnect:** Automatically recovers from serial port disconnects and APRS-IS TCP timeouts.
- **Direwolf-Compatible CSV Logging:** Parses received RF packets (Uncompressed, Compressed, Mic-E, Object, Item, Status, Telemetry) and writes Direwolf-format CSV logs to daily rotated files (`CSV_LOG_DIR`) and/or `STDOUT` (`CSV_LOG_STDOUT`) for Docker log collection.
- **Multi-Arch Docker Support:** Builds cleanly for `linux/arm64` (Raspberry Pi), `linux/arm/v7`, and `linux/amd64`.

---

## Prerequisites

1. **Transceiver:** Yaesu FTM-series mobile transceiver with built-in APRS TNC (e.g., FTM-300D, FTM-400XD, FTM-200D, FTM-100D)
2. **Data Cable:** Yaesu **SCU-58** (or SCU-40 / custom 10-pin Mini-DIN to USB-UART cable)
3. **Host:** Linux host with Docker and Docker Compose (e.g., Raspberry Pi OS)
4. **APRS-IS Credentials:** Amateur radio callsign with SSID (e.g., `JF1PEQ-10`). The 5-digit APRS-IS passcode is automatically generated from `APRS_CALLSIGN` if `APRS_PASSCODE` is not provided.

---

## Transceiver Configuration (FTM-300D Example)

Configure the transceiver to decode APRS packets internally and output them over the rear `DATA` port:

1. **Enable APRS Modem:**
   - Press and hold `[F(SETUP)]` → **`APRS`** → **`12 APRS MODEM`** → Set to **`ON`**
   - Set **`14 DATA BAND SELECT`** to the band receiving APRS (e.g., `SUB` or `MAIN`)
   - Configure **`18 MY CALLSIGN`** and beacon settings if you also transmit beacons from the radio
2. **Configure Serial Data Output:**
   - Press and hold `[F(SETUP)]` → **`DATA`** → **`1 COM PORT SETTING`**
   - **SPEED:** `9600 bps` (or `19200 bps`—must match `BAUD_RATE`)
   - **OUTPUT:** **`PACKET`** *(Do not select `WAYPOINT`)*

---

## Quick Start

### 1. Clone and Prepare

```bash
git clone this-repository-url
cd aprs-ftm-igate
```

### 2. Configure and Run

**With Docker Compose:**

Edit the `environment` values in `docker-compose.yml` (especially `APRS_CALLSIGN` and `SERIAL_PORT`; `APRS_PASSCODE` is optional and auto-generated if omitted), then start the container:

```bash
docker compose up -d
```

**With `docker run`:**

```bash
docker run -d --name aprs-ftm-igate \
  --restart unless-stopped \
  --device /dev/ttyUSB0:/dev/ttyUSB0 \
  -v "$(pwd)/logs:/var/log/aprs-ftm-igate" \
  -e SERIAL_PORT=/dev/ttyUSB0 \
  -e BAUD_RATE=9600 \
  -e APRS_CALLSIGN=JF1PEQ-10 \
  -e APRS_PASSCODE=12345 \
  -e CSV_LOG_DIR=/var/log/aprs-ftm-igate \
  -e CSV_LOG_STDOUT=true \
  aprs-ftm-igate
```

**Running directly with Go:**

```bash
APRS_CALLSIGN=JF1PEQ-10 \
APRS_PASSCODE=12345 \
SERIAL_PORT=/dev/ttyUSB0 \
BAUD_RATE=9600 \
CSV_LOG_DIR=./logs \
CSV_LOG_STDOUT=true \
go run .
```

**Generate an APRS-IS passcode via CLI:**

```bash
go run . -passcode JF1PEQ-10
# or with Docker:
docker run --rm aprs-ftm-igate -passcode JF1PEQ-10
```

---

## Environment Variables

All runtime configuration is controlled via environment variables:

| Variable | Required | Default | Description |
| :--- | :---: | :--- | :--- |
| `SERIAL_PORT` | Yes* | *(empty)* | Path to the serial device connected to the FTM `DATA` port (e.g., `/dev/ttyUSB0`, `/dev/cu.usbserial-*`). *Not enforced at startup, but required to open the radio connection.* |
| `BAUD_RATE` | No | `9600` | Serial baud rate. Supported values: `9600`, `19200`, `38400`, `57600`, `115200`. Must match the FTM `COM PORT SETTING` → `SPEED`. |
| `APRS_CALLSIGN` | **Yes** | — | Amateur radio callsign with SSID (e.g., `JF1PEQ-10`). Used for APRS-IS login and inserted into gated packets as `,qAR,<APRS_CALLSIGN>`. |
| `APRS_PASSCODE` | No | *(auto-generated)* | APRS-IS passcode corresponding to `APRS_CALLSIGN`. Automatically generated from `APRS_CALLSIGN` when omitted. |
| `APRS_SERVER` | No | `rotate.aprs2.net:14580` | APRS-IS server address in `host:port` format. |
| `LOG_RAW` | No | `false` | When `true`, prints every raw non-empty line received from the serial port to `STDERR` prefixed with `[RAW]`. Accepts `true`/`false` (`1`/`0`). |
| `CSV_LOG_DIR` | No | *(empty / disabled)* | Directory for daily UTC-rotated Direwolf-format CSV log files (`YYYY-MM-DD.log`, matching Direwolf `LOGDIR`). Created automatically if it does not exist. |
| `CSV_LOG_STDOUT` | No | `true` | When `true`, writes the Direwolf-format CSV header and rows to `STDOUT` (operational logs go to `STDERR`), enabling capture via Docker logging drivers (`docker logs`). Set to `false` to disable. |
| `TZ` | No | `Asia/Tokyo` *(Docker image)* | Timezone for operational logs written to `STDERR`. Note: CSV `isotime` and daily log file rotation always use UTC. |

---

## CSV Logging (Direwolf Format)

Received RF packets are parsed and logged using Direwolf's 22-column CSV schema:

```text
chan,utime,isotime,source,heard,level,error,dti,name,symbol,latitude,longitude,speed,course,altitude,frequency,offset,tone,system,status,telemetry,comment
```

- **Daily file logging (`CSV_LOG_DIR`):** Writes `YYYY-MM-DD.log` in UTC, adding the header row only when creating a new empty file.
- **Docker `STDOUT` output (`CSV_LOG_STDOUT=true`):** Streams pure CSV lines to `STDOUT` while status/error logs go to `STDERR`, so you can view everything via `docker logs` or export CSV cleanly with:
  ```bash
  docker logs aprs-ftm-igate 2>/dev/null > aprs.csv
  ```
