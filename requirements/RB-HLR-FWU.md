# Software High-Level Requirements — Firmware of RB devices (`FWU`)

Function: install firmware from RB-Cloud on an RB device (RB-11) connected by USB.

Requirement of all repositories: RBP-009 in [rb-platform](https://github.com/xiaprojects/rb-platform). `RBP-009-22` is
`RB-HLR-FWU-220` here. Plan: [`../docs/tech-debt/usb-firmware-update.md`](../docs/tech-debt/usb-firmware-update.md).

First step, built 2026-12-28: everything by hand, at the user's risk (owner). The other RBP-009 requirements are not built.

### RB-HLR-FWU-100 — The chosen package goes to the chosen device

**The system shall write the firmware image of the RB-Cloud package chosen by the user, whole and unchanged, from address
0x0 of the configured serial device chosen by the user, one install at a time, and shall write nothing when the package is
not in the list of RB-Cloud, does not match its MD5 or does not contain exactly one image.**

- **Parent:** none
- **Source:** `main/firmware.go` `installFirmware()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-009-10, -28, -40). Whether the image is right for the device is not checked.

### RB-HLR-FWU-180 — The user confirms the device and the package

**The OTA page shall send an install only after the user has selected the device and confirmed, and shall say before it that
the software is not checked to be right for the device.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/ota.js` `confirmRemote()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-009-16, -18). The USB serial number is not shown yet.

### RB-HLR-FWU-220 — The port is left alone during an install

**The system shall not open, under any of its names, the serial port of a device while its firmware is being written.**

- **Parent:** none
- **Source:** `main/firmware.go` `serialHeld()`; its callers in `main/remotesensor.go`, `main/network.go`, `main/gps.go`
- **Verification:** test
- **Derived:** yes

Derived (RBP-009-22). The FLARM and radio readers do not ask yet: their ports are other devices.

### RB-HLR-FWU-240 — A port in use is not written

**The system shall write nothing, and shall name the program, when a program still has the port open 10 s after the system
stopped using it.**

- **Parent:** none
- **Source:** `main/firmware.go` `takeSerialPort()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-009-24, which says 5 s: a reader of RB-01 can take 3.5 s to end).

### RB-HLR-FWU-380 — The port is given back

**The system shall use the port again after every install, whatever its result.**

- **Parent:** none
- **Source:** `main/firmware.go` `installFirmware()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-009-38).
