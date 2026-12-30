# Software High-Level Requirements — Firmware of RB devices (`FWU`)

Function: install firmware from RB-Cloud on an RB device (RB-02, 04, 05, 07, 09, 11) connected by USB.

Requirement of all repositories: RBP-010 in [rb-platform](https://github.com/xiaprojects/rb-platform). `RBP-010-22` is
`RB-HLR-FWU-220` here. Plan: [`../docs/tech-debt/usb-firmware-update.md`](../docs/tech-debt/usb-firmware-update.md).

Built 2026-12-28: everything by hand, at the user's risk (owner). Built 2026-12-30: the packages that match each device are
offered first (-560 to -720), and the settings of the device are kept (-300). The other RBP-010 requirements are not built.

### RB-HLR-FWU-100 — The chosen package goes to the chosen device

**The system shall write the firmware image of the RB-Cloud package chosen by the user, unchanged and whole but for the settings
that it keeps (RB-HLR-FWU-300), from address 0x0 of the configured serial device chosen by the user, one install at a time, and shall write nothing when the package is
not in the list of RB-Cloud, does not match its MD5 or does not contain exactly one image.**

- **Parent:** none
- **Source:** `main/firmware.go` `installFirmware()`; `main/firmwaresettings.go` `writeFirmware()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-010-10, -28, -40). The content of the image is not checked.

### RB-HLR-FWU-180 — The user confirms the device and the package

**The OTA page shall send an install only after the user has pressed INSTALL and confirmed, with the device named or selected by
the user. It shall say before it that the update is to be done on the ground, that the settings are kept
or it is asked again, and, in MANUAL, that the software is not checked to be right for the device or does not match it.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/ota.js` `confirmRemote()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-010-16, -18, -28, -30). The USB serial number is not shown yet.

### RB-HLR-FWU-220 — The port is left alone during an install

**The system shall not open, under any of its names, the serial port of a device while its firmware is being written.**

- **Parent:** none
- **Source:** `main/firmware.go` `serialHeld()`; its callers in `main/remotesensor.go`, `main/network.go`, `main/gps.go`
- **Verification:** test
- **Derived:** yes

Derived (RBP-010-22). The FLARM and radio readers do not ask yet: their ports are other devices.

### RB-HLR-FWU-240 — A port in use is not written

**The system shall write nothing, and shall name the program, when a program still has the port open 10 s after the system
stopped using it.**

- **Parent:** none
- **Source:** `main/firmware.go` `takeSerialPort()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-010-24, which says 5 s: a reader of RB-01 can take 3.5 s to end).

### RB-HLR-FWU-300 — The settings of the device are kept, or the user is asked

**The system shall write no byte of the nvs partitions of the device when its partition table and that of the image have them in the
same place, and shall otherwise write nothing until the user has accepted that the settings and the compass calibration can be
erased.**

- **Parent:** none
- **Source:** `main/firmwaresettings.go` `writeFirmware()`; `web/RB-01/plates/js/ota.js` `confirmRemoteErase()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-010-30). The image of an RB-02 covers them at 0x9000, that of an RB-11 ends before them. When the user accepts, the whole
image is written.

### RB-HLR-FWU-380 — The port is given back

**The system shall use the port again after every install, whatever its result.**

- **Parent:** none
- **Source:** `main/firmware.go` `installFirmware()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-010-38).

### RB-HLR-FWU-560 — A version has a number only as N.N.N

**The system shall read a version of exactly `N.N.N`, each part from 0 to 9, as the number major × 100 + minor × 10 + build, and
any other version as one without a number.**

- **Parent:** none
- **Source:** `main/firmwarematch.go` `firmwareVersionNumber()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-010-56). `1.7.4` is 174; `1.10.0` and `1.7.4-3-gabc1234` have none.

### RB-HLR-FWU-580 — The name of a package tells its image and number

**The system shall take the image name and the number of a package from its name, `<image name>-<number>-<YYYYMMDD>`, read from the
end, and shall take an RB-11 package named without `RB-11-` as if it had it.**

- **Parent:** none
- **Source:** `main/firmwarematch.go` `firmwarePackageName()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-010-58). The date is not compared.

### RB-HLR-FWU-600 — A match is the same image and a higher number

**The system shall call a package a match for a device only when its image name is the whole image name of the last hello of that
device, less than 30 s old, and its number is higher than the number of the version in that hello, and shall refuse to install any
other package that was not asked for in MANUAL.**

- **Parent:** none
- **Source:** `main/firmwarematch.go` `firmwareMatches()`; `main/firmware.go` `handleFirmwareInstallPost()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-010-16, -60). A wrong image leaves the display dark or wrong. Checked again at the install: another device can have
been connected since the page was read.

### RB-HLR-FWU-620 — The page opens in AUTO

**The OTA page shall open in AUTO, and show every package of RB-Cloud for the products of this function only after the MANUAL
button is pressed.**

- **Parent:** none
- **Source:** `web/RB-01/plates/js/ota.js` `remoteManualToggle()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-010-62). The upload of a file is not built.

### RB-HLR-FWU-720 — AUTO offers the matches, or says why there is none

**In AUTO the system shall offer for each configured serial device only its matches, the newest first, shall say why when there is
none, and shall install nothing by itself.**

- **Parent:** none
- **Source:** `main/firmwarematch.go` `firmwareOffers()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-010-18, -72). The reasons: no hello, no image name, another product, a version without a number, no list from RB-Cloud,
no newer package.
