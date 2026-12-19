[![CI](https://github.com/xiaprojects/roastbeef/actions/workflows/ci.yml/badge.svg)](https://github.com/xiaprojects/roastbeef/actions/workflows/ci.yml)
[![Discord](https://img.shields.io/badge/Discord-RB--Avionics-5865F2?logo=discord&logoColor=white)](https://discord.gg/G4u6kjmrUG)

# RB-Avionics: RB-01 and RB-03 &#9992;

Open-source, open-design avionics for experimental and light aircraft, built on a Raspberry Pi.
This repository is the software of two products, built from the same daemon and the same web
files:

| Product | What it is | Pilot interface |
|---|---|---|
| **RB-01** | Panel display: Raspberry Pi 5 behind a round 480×480 (80 mm) or rectangular HDMI/DSI display | Full-screen HMI on its own display, plus any tablet or RB-06 on its Wi-Fi |
| **RB-03** | Remote box: Raspberry Pi Zero 2 W in a fanless aluminium case, with no display of its own | The same HMI on tablets and phones over Wi-Fi, plus GDL90/NMEA for your EFB |

Build designs, with pictures, are in the wiki:

| Build | Board | Case |
|---|---|---|
| [RB-01 round display](https://github.com/xiaprojects/roastbeef/wiki/Build-example-7:-Round-display) | Raspberry Pi 5 | 3D-printed, 200 g, aluminium EMC shield, 480×480 touch display, 3D model on [Thingiverse](https://www.thingiverse.com/thing:7162277) |
| [RB-03 basic](https://github.com/xiaprojects/roastbeef/wiki/Build-example-4:-Basic) | Raspberry Pi Zero 2 W | Aluminium, 100 g, 125 × 35 × 65 mm, fanless, tested at 70 °C |
| [Remote displays](https://github.com/xiaprojects/roastbeef/wiki/Build-example-8:-Remote-Display) | RB-05 / RB-07 (ESP32-S3) | Wired to RB-01/RB-03 by USB or UART, or wireless by BLE |

RB-01 grew out of [Stratux](https://github.com/stratux/stratux): it keeps the multi-band traffic
receiver and the EFB outputs, and adds an attitude, navigation, engine and alerting display on top.

> **Not certified.** RB-Avionics is for experimental use. Read the [Disclaimer](#disclaimer).

## Architecture in the aircraft

```mermaid
flowchart LR
    subgraph sensors["Sensors"]
        GPS["GNSS u-blox<br/>(UART)"]
        IMU["IMU + magnetometer<br/>barometer, pitot<br/>(I²C)"]
        TEMP["OAT / EGT / CHT<br/>(SPI)"]
    end

    subgraph radios["USB receivers"]
        SDR1090["RTL-SDR 1090 MHz<br/>ADS-B / Mode S"]
        SDRVOR["RTL-SDR VHF<br/>VOR / LOC / GS, COM"]
        TBEAM["T-Beam 868 MHz<br/>OGN / FLARM RX + TX"]
    end

    subgraph rb["RB-01 (Pi 5) / RB-03 (Pi Zero 2 W)"]
        D["stratuxrun daemon<br/>traffic fusion, AHRS,<br/>alerts, flight log"]
        HMI["RB-01 HMI<br/>http://192.168.10.1/RB-01"]
        D --- HMI
    end

    EMS["Engine sensors<br/>rb-ems-go"] -- "POST /setEMS" --> D
    RADIO["KRT2 COM radio<br/>(RS-232)"] <--> D
    sensors --> D
    radios --> D

    D -- "HDMI / DSI" --> PANEL["RB-01 panel display"]
    D -- "Wi-Fi: HMI" --> TAB["Tablets, phones,<br/>RB-06 Android display"]
    D -- "Wi-Fi: GDL90 / NMEA / X-Plane" --> EFB["EFB apps<br/>SkyDemon, ForeFlight,<br/>EasyVFR"]
    D -- "Bluetooth LE NMEA" --> RB05["RB-05 traffic display,<br/>BLE apps"]
    D -- "USB serial NMEA<br/>$RBATT / $RBAIR, PFLAA,<br/>RMB / APB" --> RB09["RB-09 slave display,<br/>EFIS, autopilot"]
    D -- "alerts" --> RB08["RB-08 voice box<br/>TTS, voice commands"]
    D -- "LTE" --> CLOUD["RB-Cloud<br/>flight logs, alerts"]
```

- **Inputs.** GNSS on the Pi UART; IMU, magnetometer, barometer and the MS4525DO pitot sensor on
  I²C; thermocouples on SPI. RTL-SDR dongles receive 1090 MHz, 978 MHz UAT, 868 MHz OGN/FLARM,
  AIS and VHF navigation and COM. Engine data comes from `rb-ems-go` over HTTP.
- **Outputs.** The RB-01 HMI in any browser; GDL90, FLARM NMEA and X-Plane over Wi-Fi; NMEA over
  Bluetooth LE and USB serial for displays, EFIS and autopilots; spoken alerts through RB-08;
  flight logs to RB-Cloud.
- **Power.** A full RB-01 + RB-06 installation draws 2.5 A (3 A peak) at 12 V; see
  [power budget](docs/hardware/power-budget.md). On RB-01 the Raspberry Pi 5 Active Cooler is
  mandatory; RB-03 is fanless.

More detail: [architecture](docs/architecture.md), [hardware](docs/hardware/README.md),
[integration guide](docs/integration/README.md), [HTTP API](docs/http-api.md).

## Screenshots

Captured from the RB-01 HMI at real panel sizes.

| | |
|---|---|
| ![Synthetic vision with traffic](docs/images/readme/synthview-traffic.png) | ![Synthetic vision with 3D terrain and glide range](docs/images/readme/synthview-glide.png) |
| **Synthetic vision**: 3D terrain, traffic with predicted path, flight path marker | **Glide range** drawn on the 3D terrain |
| ![Primary flight display](docs/images/readme/pfd.png) | ![Six-pack](docs/images/readme/sixpack.png) |
| **Attitude** with speed and altitude tapes, QNH | **Six-pack** steam gauges |
| ![VOR HSI](docs/images/readme/vor-hsi.png) | ![Moving map with terrain](docs/images/readme/map-terrain.png) |
| **HSI** with VOR from the SDR receiver | **Moving map** with terrain colouring and glide ring |
| ![Engine monitor](docs/images/readme/ems.png) | ![Aircraft status](docs/images/readme/aircraft-home.png) |
| **Engine monitor** gauges and limits | **Aircraft home**: status of every subsystem |
| ![METAR and TAF](docs/images/readme/weather.png) | ![Performance](docs/images/readme/performance.png) |
| **METAR / TAF** decoded per airfield | **Performance** compared with the aircraft's own trained baseline |
| ![Radio](docs/images/readme/radio.png) | ![Alert](docs/images/readme/alert.png) |
| **COM radio** control with frequency names | **Alert** banner over the flight display |
| ![Sensors](docs/images/readme/sensors.png) | ![Airfields in glide reach on the round display](docs/images/readme/airfields-glide-round.png) |
| **Sensors** health page | **Airfields in glide reach** on the round 480×480 display |

## Major features

**Flight instruments**
- Attitude display with speed and altitude tapes, flight path marker and trend vectors
- Six-pack, heading, HSI, turn and slip, G-meter, variometer and altimeter pages
- Synthetic vision: 3D terrain and traffic with 60 s predicted paths
- AHRS from the internal IMU, or from an external source (network or `$RBATT` serial) with
  automatic fail-over; support for many IMU, magnetometer and barometer chips
- Indicated airspeed from an MS4525DO pitot sensor

**Navigation**
- Moving map with terrain colouring, airfield database and one-tap direct-to
- Glide range on the 2D map and in 3D, with the list of airfields in glide reach
- VOR, localizer and glide slope decoded from an RTL-SDR dongle
- Route guidance to an autopilot or EFIS as NMEA `RMB`/`APB`/`XTE`/`BOD`
- METAR and TAF, decoded on the display

**Traffic** (from Stratux)
- 1090 MHz ADS-B and Mode S with distance estimate, 978 MHz UAT, 868 MHz OGN/FLARM, AIS
- OGN/FLARM transmit through a T-Beam
- Radar page and traffic on map and synthetic vision
- Output to EFBs as GDL90, FLARM NMEA and X-Plane over Wi-Fi, Bluetooth LE and serial

**Engine and aircraft**
- Engine monitor: oil, RPM, manifold pressure, EGT/CHT bars, fuel, battery, with colour bands
- Icing advisories (carburettor and airframe) and air quality page
- Performance indicators against the aircraft's trained baseline
- Hobbs meter, logbook, checklists, timers, switchboard and camera pages

**Alerts and voice**
- One alert list for engine limits, GPS loss, sensors, radio and autopilot events
- Spoken terrain warnings below a minimum height above ground
- Spoken alerts through the RB-08 voice box, with push-to-talk and voice commands

**Radio**
- KRT2 COM radio control over RS-232
- RTL-SDR receiver with dual watch, squelch and volume

**System**
- Settings, sensors status, GNSS diagnostics and storage pages on the display
- Keypad and rotary knob navigation on every page
- SQLite flight log with replay, and upload of flight logs and alerts to RB-Cloud
- Standalone simulator (`web/RB-01/simulator.html`) that runs the HMI with no daemon
- Software images on [GitHub releases](https://github.com/xiaprojects/roastbeef/releases)

## Disclaimer

This repository offers code and binaries that can help you to build your own avionics device. We do
not take any responsibility for what you do with this code. When you build a device, you are
responsible for what it does. There is no warranty of any kind provided with the information, code
and binaries you can find here. You are solely responsible for the device you build. RB-01 and RB-03
are not certified avionics and must not be the only source of any information needed for the flight.

## Building

The RB-Avionics SD card is built with the scripts in [image_build_rb/](image_build_rb/Readme.md).
To build the software itself, see [building](docs/building.md) and [dev setup](docs/dev-setup.md).

The receiver hardware is the same as Stratux: the
[Stratux build guides](https://github.com/stratux/stratux/wiki/Building-Stratux) and
[supported hardware list](https://github.com/stratux/stratux/wiki/Supported-Hardware) still apply.

## Developing

See the [developer documentation](docs/README.md) for an index. Key starting points:
[architecture](docs/architecture.md), [building](docs/building.md),
[dev setup](docs/dev-setup.md), and the [integration guide](docs/integration/README.md).

## Docs in repository vs. in wiki

User facing documentation is stored in the wiki because the wiki is:

1. Easer to edit (via browser, without needing a PR)
1. Automatically published

Developer documentation is stored in the repository because:

1. Developer documentation is typically tied tightly to code. Changes to code and developer documentation should occur together in this case. Code releases are tied to their developer documentation.
1. In-repository markdown enables PRs and PR review, ensuring accuracy and alignment with other developers.

## License

RB-Avionics is open source and open design. This repository is dual-licensed by XIAPROJECTS SRL:

1. **GNU Affero General Public License v3.0** (`AGPL-3.0-only`): the community edition, free for all
   builders and personal use. The full text is in [LICENSE](LICENSE). If you distribute this software or a
   modified version, or let others use a modified version over a network, you must offer them its
   complete source code under the same licence.
2. **Commercial licence** from XIAPROJECTS SRL, for products and services that cannot meet the
   AGPL-3.0 terms, for example closed-source devices, firmware or services. Ask through
   [www.rbavionics.com](https://www.rbavionics.com) or the [Discord community](https://discord.gg/G4u6kjmrUG).

Copyright © 2023-2026 XIAPROJECTS SRL.

RB-01 is a fork of [Stratux](https://github.com/stratux/stratux). Code from Stratux and its
contributors stays under the BSD 3-Clause licence in [LICENSE-STRATUX](LICENSE-STRATUX), and those
files keep their original copyright headers. `dump978/` is GPL-2.0-or-later and its `fec/` is
LGPL; the browser libraries under `web/` (AngularJS, Mobile Angular UI, Chart.js, OpenLayers,
three.js and others) keep their own licences.
