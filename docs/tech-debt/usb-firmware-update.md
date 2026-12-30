# Firmware update of RB-02 and RB-11 devices over USB

**Status:** plan, written 2026-12-25, with the owner's answers of 2026-12-25 and 26 (§9). **First step built 2026-12-28, not on a Raspberry Pi yet:**
the user picks an RB-11 package of RB-Cloud and a device on the OTA page, and RB-01 installs it with `esptool`, all by hand and at the user's risk
([§12.5](#125-part-2-through-rb-01)). **Built 2026-12-30:** the packages that match each device are shown first, for the RB-02 family too
([§12.8](#128-auto-and-manual)). The upload of a file and the guards of this plan are not built.

- **Next: the simulated update of an RB-11** with a package from RB-Cloud, [§12](#12-simulated-update-of-an-rb-11-from-rb-cloud) (2026-12-28).

- **The requirement** is RBP-010 in [rb-platform](https://github.com/xiaprojects/rb-platform). If this page and RBP-010 disagree, RBP-010 wins.
- **You want to build it?** Start at [§11](#11-for-builders).

RB-01 updates the firmware of an ESP32 device connected to it by USB: the RB-02 family
(`../rb-esp`: RB-02, 04, 05, 07, 09) and the RB-11 family (`../rb-remote-sensor`). The user opens
the OTA page, picks the device, uploads a `.bin` file and waits for the result. No laptop with
flashing tools, and no need to unplug the device.

The update of RB-01 itself is another subject: [ota-improvements.md](ota-improvements.md).

## 1. The seven steps

| # | Step | What RB-01 does | Section |
|---|---|---|---|
| 1 | Detect the remote devices | The OTA page gets a **Remote devices** panel, filled from the settings and from USB | §4.1 |
| 2 | Select the device | A combobox with the mapped devices | §4.1 |
| 3 | Upload the image | One `.bin` file. **Compatibility is not checked**, and the page says so | §4.2 |
| 4 | Stop the serial port | Only that port is closed, and nothing may open it until step 7. The rest of RB-01 keeps running | §4.3 |
| 5 | Run the update program | `esptool`, as a child process of the daemon | §4.4 |
| 6 | Wait for the end | Progress, result and error text on the page | §4.5 |
| 7 | Restore the serial port | The port is released **on every outcome**, also after a failure, then checked | §4.6 |

## 2. Facts that shape the plan

Checked on 2026-12-25 in the source of the three repositories and in built images.

| # | Fact | Consequence |
|---|---|---|
| F1 | Both families publish one **merged image** (bootloader, partition table, application) for address `0x0` | One file to upload, one address |
| F2 | On **RB-02** the settings (`nvs`, `0x9000` to `0xF000`) are *inside* the merged image, filled with `0xFF`. Writing the whole file **erases the settings and the compass calibration** | Accepted (owner). The page warns before the start (§4.2) |
| F3 | On **RB-11** `nvs` is at `0x200000`, after the application, so the merged image does not touch it | An RB-11 keeps its settings, with no work in RB-01 |
| F4 | `esptool` is in every RB-01 image and is updated at every release (owner). The image scripts do not fix its version | RB-01 must work with version 4 and version 5 (§4.4) |
| F5 | `esptool` 5.3.1 refuses an application built for another chip before it writes, unless `--force` is given. It looks at the first byte of the file, so it does not work for a merged ESP32-P4 image, which begins with `0xFF` | Free protection for ESP32-S3 and C3. Never pass `--force` |
| F6 | It cannot know the **panel**. A 2.1" image on a 2.8" display has the right chip and is accepted | The screen may stay dark. The cure is to flash the right file |
| F7 | The existing `ogn/` and `softrf/` scripts stop the whole `stratux` service | Not usable here: the page and the instruments would stop too |
| F8 | Five places open serial ports, and each one reopens a closed port by itself after 1 to 10 s | Closing the port is not enough: it needs a hold (§4.3) |
| F9 | `closeSerial()` closes in the background and returns at once | RB-01 must check that the port is really closed |
| F10 | `debian/10-stratux.rules` calls every `303a:1001` device `/dev/serialin`. That is the USB identity of an RB-11 (ESP32-C3), and of any ESP32-S3 using its built-in USB | RB-01 may open the device as its GPS. The hold must cover the GPS reader too |
| F11 | `rb-prestart.sh` links `/dev/serialout_nmea0` to a fixed `/dev/ttyACM1` | If the device returns with another number, the link is wrong (§4.6) |

## 3. Stable names

A udev rule on the USB serial number (the MAC address of the ESP32) is the real cure for F10 and F11: item T3 of
[sensor-quorum.md](sensor-quorum.md), still open. This plan works without it, but cannot always reconnect by itself.

## 4. Design

### 4.1 Detect and select (steps 1 and 2)

The combobox lists the ports **mapped in the settings**: `SerialOutputs`, `AttitudeSerialInDevice` and
`RemoteSensorDevices`. Two entries that are the same physical port are one row. The GPS, FLARM and radio ports
are not listed.

For each one the daemon follows the link to the real port and reads the USB data from `/sys`:

```
/dev/serialout_nmea0   ESP32 USB (303a:1001)   serial AA:BB:CC:DD:EE:FF   ready
/dev/serialout_nmea1   not a USB port          cannot be updated
/dev/ttyACM3           not connected
```

- A port with no USB device behind it is shown disabled, with the reason. A TTL or RS232 wire
  carries data but cannot put the ESP32 in update mode.
- `303a:1001` does **not** prove that it is an RB device: a T-Beam S3 Supreme has the same identity.
  The serial number is what the user can compare.
- The USB serial number is the identity for the whole update. The `/dev/ttyACMn` number can change.
- The ESP32-P4 displays have a "USB to UART" connector, with another USB identity. They are
  listed, but untested (§8).

The product, software version, serial number, chip and image name of a running device are in its hello `$RBDSP`. RB-01 keeps the last
one of each port and serves it at `GET /devices` (`main/rbdsp.go`). The combobox shows them. Do not build a second table here. For an
RB-11 on its built-in USB, the serial number of the hello is the USB one without the colons.

### 4.2 Upload (step 3)

The kiosk has no files to choose from, so the user opens `http://192.168.10.1/RB-01/#/ota` on a phone or a laptop
connected to RB-01. The progress is visible on both.

**Compatibility is not checked.** The confirmation says it plainly:

> **Update /dev/serialout_nmea0 (AA:BB:CC:DD:EE:FF)?**
> File: RB-02-1.7.4-TOUCH-30hz-GPS-2.8.bin, 1.7 MB
> RB-01 does not check that this file is right for this device. A wrong file can leave the
> device not working until the right one is installed.
> **The settings and calibrations of the device can be erased. Write them down first.**
> The device stops working during the update. Do it on the ground, and do not remove power.

The content of the file is **not checked at all** in this version (owner, 2026-12-25). A ZIP or an application without
bootloader is written as it is, and the device does not start until the right file is installed. The check is in the
roadmap, item C.

Two limits protect RB-01, not the device: an empty file is refused, and the upload stops at 16 MB
(`http.MaxBytesReader`). The SHA-256 is computed and shown, to compare with the release.

The file goes to a new folder in `/tmp`, under a name chosen by RB-01, never the name sent by the browser. It is
deleted when the update succeeds, when another file is uploaded, or after 15 minutes without use. After a failure it stays, for
RETRY (§5).

### 4.3 Stop the serial port (step 4)

One new function, `openSerialPort(cfg)`, replaces `serial.OpenPort` in the five places of F8:

| Opener | File | Tries again every |
|---|---|---|
| `serialOutWatcher` | `main/network.go` | 10 s |
| `attitudeSerialManager` | `main/remotesensor.go` | 4 s |
| `flarmSerialManager` | `main/gps.go` | 4 s |
| `pollGPS`, `detectOpenSerialPort` | `main/gps.go` | 4 s |
| `openRadioSerial` | `main/radio.go` | by `radioThread` |

It refuses a port that is **held**. The hold is on the real port, after following the links, so `/dev/serialin`
and `/dev/serialout_nmea0` on the same device are both refused. The check and the open are under one lock: no
reader can slip in between. `ping.go`, `pong.go` and `lowpower_uat.go` also call `serial.OpenPort`, on ports that belong to other
hardware: they stay as they are.

The sequence:

1. Set the hold.
2. Close the port in the opener that has it.
3. Wait, up to 5 s, until **no process** has the port open. RB-01 looks in `/proc/*/fd`, which also finds another
   program using it.
4. If the port is still open: stop here, release the hold, and name the program. Nothing was written.

While a port is held, the `attitude-serial-feed` alert is not raised for it: the silence is expected. The instruments
that depend on the device show no data, as they do when it is unplugged.

### 4.4 Run the update program (step 5)

```
esptool --chip auto --port /dev/ttyACM1 --before default-reset --after hard-reset
        write-flash --flash-mode keep --flash-freq keep --flash-size keep
        0x0 image.bin
```

- `--port` is the real port, not the link.
- Started with `exec.Command` and a list of arguments. No shell, no `nohup`, never `--force`.
- `keep`: the image already has the right flash parameters.
- **Version of `esptool`.** The line above is for version 5. Version 4 has the program `esptool.py` and names with `_`
  (`write_flash`, `default_reset`, `--flash_mode`). RB-01 asks for the version once and uses the names that belong to it. Version 5
  still accepts the old ones, with a warning, but a later one may not.

**The whole file is written at `0x0`, as it is** (owner, 2026-12-26). RB-01 does not look inside it. The effect on the settings
comes from the layout of each family:

| Family | After the update |
|---|---|
| RB-02 | Settings and compass calibration are erased. The device starts as new: set it up and calibrate it again |
| RB-11 | Settings and calibration stay, because they are behind the end of the file. RB-01 does not erase them |

### 4.5 Wait for the end (step 6)

One update at a time. The states, in order:

`uploaded` → `stopping port` → `connecting` → `writing 42 %` → `verifying` → `restarting device` → `restoring port` → `done`

or `failed: <reason>`, with the last lines of `esptool`.

- The percentage comes from the output of `esptool`. If the text cannot be read, the page shows "writing" with no number.
  The result comes only from the exit code.
- No output for 60 s: the program is stopped and the update has failed. The limit is on *silence*, not on the total time.
- There is **no cancel** once writing has started.
- Closing the page does not stop the update. The page reads the status again when it is reopened.
- Start, file name, SHA-256, `esptool` version, device serial number and result are written to the daemon log.

RB-01's own update, restart, reboot and shutdown are refused while a device is being written. A power cut cannot be
refused: see §5.

### 4.6 Restore the serial port (step 7)

1. Wait up to 15 s for the same USB **serial number** to come back.
2. Release the hold. This happens on every path, with `defer`: success, failure, timeout or panic.
3. The opener of §4.3 reconnects by itself, within 10 s.
4. Check the result:

| Found | The page says |
|---|---|
| Same serial number, configured name points to it | "Done", then "receiving data" for a port that is read |
| Same serial number, but the configured name points elsewhere (F11) | "Updated. The device is now /dev/ttyACM3 but the settings use /dev/serialout_nmea0: restart RB-01" |
| Not back | "Written, but the device did not come back. Unplug it and plug it in again" |

"Done" means that the file was written and verified and that the device came back. It does not mean that it is
the right firmware. The page asks the user to check the version on the display of the device (RB-02), or that
its data arrives (RB-11).

## 5. When something goes wrong

The program that receives the update is in the permanent memory of the ESP32. **A device with a broken or half-written
firmware can be updated again without pressing its button: it is enough to start `esptool` again** (owner, from use on the
bench, 2026-12-25). So the cure is the same in every case.

After a failure the page shows **RETRY**. It starts `esptool` again with the same file and the same confirmation, with no new
upload. RB-01 does not retry by itself: a person decides. RETRY looks for the device by its **USB serial number**, not by its port:
after the cable is plugged in again, the port number can be another one.

| Case | Result | What the user does |
|---|---|---|
| Wrong chip | Refused before writing | Upload the right file |
| Right chip, wrong panel or variant | It starts, but the screen is dark or the functions are wrong | Upload the right file |
| Not a firmware file | Written, and the device does not start | Upload the right file |
| USB cable pulled while writing | Failed. The device does not start | Plug it in, RETRY |
| The device does not answer `esptool` | Failed, nothing written | RETRY. If it repeats, unplug and plug in |
| RB-01 restarts or loses power while writing | `esptool` stops with it. The hold disappears with the daemon | Upload again |

A broken device must therefore stay in the list, with its USB data, also when it sends nothing.

There is no automatic return to the old firmware. The user keeps the previous file. A real rollback comes with
roadmap item B.

## 6. Safety

- **No check that the aircraft is on the ground** in this version (owner, 2026-12-26). An update can be started in flight, and the
  device is then off until it ends, or longer if it fails. What remains is the confirmation, which says to do it on the
  ground. The check is in the roadmap, item E. This goes into the FHA row.
- **Always a person.** Nothing starts an update by itself, and the confirmation names the device and the file.
- **It can remove the horizon.** If the selected device is the active source of attitude, air data or heading, the
  confirmation says so.
- **After the update** an RB-02 has no settings and no compass calibration. Set it up and calibrate it. Then attitude, compass and air data must be compared with another source before flight, for every device. This goes
  in the manuals of RB-01, RB-02 and RB-11.
- **Who can do it:** anybody on the RB-01 network, as for the update of RB-01 today (owner, 2026-12-25). No RB-01 address asks for
  a password. This is different from `$RBCMD`, which only the RB-01 screen may send unless the pilot allows more: a file
  has to come from a phone or a laptop.

## 7. Interface

| Method and path | Body | Answer |
|---|---|---|
| `GET /firmware/devices` | none | `{tool: "5.x" or "", devices: [{id, path, tty, usbId, usbSerial, updatable, reason, activeSource}]}` |
| `POST /firmware/image` | multipart, `file` | `{image, size, sha256}` |
| `POST /firmware/flash` | `{device, usbSerial, image, confirmed}` | `202` started |
| `GET /firmware/status` | none | `{state, percent, device, file, message, log, started, ended}` |

Errors: `409` an update is running, or not confirmed, or the USB serial number at that port is no longer the one shown.
`404` unknown device or image. `413` too big. `422` empty file. `503` `esptool` missing. RETRY is a new
`POST /firmware/flash` with the same `image`.

The page asks for the status once a second while an update runs. A websocket is not needed.

| File | Content |
|---|---|
| `main/serialhold.go` | the hold and `openSerialPort()` |
| `main/firmware.go` | devices, image, `esptool`, states |
| `main/firmware_rest.go` | the four addresses |
| `main/network.go`, `remotesensor.go`, `gps.go`, `radio.go` | use `openSerialPort()` |
| `web/RB-01/plates/ota.html`, `js/ota.js` | the Remote devices panel |

To update with the code: `docs/http-api.md`, `AGENTS.md`, `DEVELOPMENT.md` if the new tests need something, a new
`requirements/RB-HLR-FWU.md`, and the FHA with a new row, "a device gets firmware that is wrong or not complete".

## 8. Work and tests

The steps, one pull request each, are in [§11](#11-for-builders).

**Bench measurements, by hand, before the engine is written.** They need no code: stop stratux on a bench unit, or use a PC, and
run the command of §4.4. They can change the design:

| To measure | Why |
|---|---|
| Does the `/dev/ttyACMn` number change after the update? | F11, §4.6 |
| What does an RB-02 show after the update, with its settings erased? What does an RB-11 keep? | F2, F3: for the page and the manuals |
| The second start of `esptool` after a cable pulled at 50 %, and after a file that is not firmware | §5. Known to work; record the chip, the board and the `esptool` version |
| Time for each family | For the page and the manual. Do not guess it |
| Does it work through a USB hub and a long cable, as in the aircraft? | Errors appear there, not on the desk |
| ESP32-P4 through its "USB to UART" connector | Not tested at all |

**Automatic tests (Go):**

- **Hold:** two links to one port are both refused; released after success, failure, timeout and panic; no opener gets the port
  while it is held.
- **File:** written whole at `0x0`, byte for byte, whatever it contains.
- **Program:** a fake `esptool` that succeeds, fails, stays silent, or prints unknown text; version 4 and version 5; missing.
- **Retry:** a failure, then success with the same image and no upload.
- **Requests:** a second update while one runs; a device swapped after the confirmation; a file name with `../`.

## 9. Decisions

**Taken by the owner, 2026-12-25 and 26**

| # | Question | Answer |
|---|---|---|
| D1 | Who may start an update? | Anybody on the RB-01 network |
| D2 | Check the file or the compatibility? | Not in this version. Roadmap, item C |
| D3 | How do units get `esptool`? | It is in the images and updated at every release |
| D4 | Can a broken device be updated again? | Yes, without its button: start `esptool` again |
| D5 | Refuse an update when the aircraft is moving? | Not in this version. Roadmap, item E |
| D6 | Keep the settings of the device? | No. The file is written whole |
| D7 | Which devices are listed? | Those mapped in the settings. A new RB-11 is mapped first, then updated |

## 10. Roadmap

None of this is part of RBP-010: each item needs its own requirement. Suggested order: **E, C0, A, C1, B, C2, D.** E, C0, A and C1 reuse everything above.
B needs new firmware in both families. D needs B and C to be safe.

### A. Download the package with the RB-01 cloud update

The image arrives from RB-Cloud instead of a file on a phone. Steps 4 to 7 do not change.

**For RB-11 the packages are already on RB-Cloud**, one for each image, and `GET /updates/remote?model=RB-11` lists them. So RB-01
downloads the package of the connected device directly. The format, the choice of the package and the test are in
[§12](#12-simulated-update-of-an-rb-11-from-rb-cloud). The points below are the earlier idea, still open for RB-02:

- An RB-01 OTA package puts the images and a list in one folder, for example `/opt/stratux/firmware/`. The page then
  offers "From the library" next to "Upload".
- **The installed version does not fit as it is.** `/opt/stratux/<component>.version` holds one number for the whole unit,
  but there can be two RB-11 with different firmware. The version must belong to the device, by USB serial number.
- RB-02 has many variants, each in up to three pixel clocks. The list must describe every image: family, chip, panel,
  variant, pixel clock, version, SHA-256. C needs the same list.

### B. Update with two application partitions

The device receives the new firmware **while it keeps working**, writes it to the free partition, restarts, and goes back
to the old one if the new one does not start well. This solves the interrupted update and gives a real rollback.

- `../rb-ems-esp32` already has this layout (`ota_0`, `ota_1`, `otadata`) and the ESP-IDF rollback option enabled. Start from it.
- **RB-11** (4 MB) has just enough space, with the settings where they are now:

  | Partition | Address | Size |
  |---|---|---|
  | `ota_0` | `0x10000` | `0x1F0000` |
  | `nvs` | `0x200000` (as today) | `0x6000` |
  | `otadata` | `0x206000` | `0x2000` |
  | `ota_1` | `0x210000` | `0x1F0000` |

- **RB-02** (16 MB, P4 32 MB) has plenty of space, and `nvs` can stay at `0x9000`. `otadata` does not fit before `0x10000`
  (only `0x1000` is free), so it goes after `ota_0`.
- Changing the layout needs **one last update with `esptool`**. The feature in this plan is the way to do it on installed
  devices.
- A transfer protocol on the serial port is needed. `$RBCMD` can start it, but its 82-character lines are too short for
  the data.
- "Started well" must be defined per family. At least: display and sensors initialised, and data on the port for some seconds.

### C. Signed updates with compatibility check

Two different questions: *is this file really from us?* (signature) and *is it for this device?* (compatibility).

1. **C0, the file only.** RB-01 warns when the file is not a merged image (no partition table at `0x8000`), or when the chip in the
   file is not the chip of the device. No signature and no change in the devices. This is the check left out by decision D2.
2. **C1, in RB-01.** The list of A is signed, and RB-01 has the public key. RB-01 checks the signature, the SHA-256, and that
   chip, panel and variant match the device. Use the same key and tool as item 8 of
   [ota-improvements.md](ota-improvements.md).
3. **The device must say what it is.** The hello `$RBDSP` of the RB-02 family already has the product, the display size, the version,
   the features and the serial number; RB-01 reads it. Chip, exact board and pixel clock are missing there. RB-11 sends version, serial number, chip
   and image name.
4. **C2, in the device,** together with B: the firmware checks the signature before it uses the new partition.

ESP32 *Secure Boot* is **not** proposed: it burns fuses that cannot be restored, and it would stop builders from
installing their own firmware, on an open source product. The upload of an unsigned file stays available, marked "not verified".

### D. Direct download by the device over Wi-Fi

The ESP32 downloads its firmware from the RB-Avionics cloud, without RB-01.

- **Needs B and C first.** RB-01 is not there to check the file or to repair the device.
- **Ground only is harder.** The device must know by itself that it is on the ground. An RB-02 with no GPS cannot. The user must
  start it on the device, and displays without touch need another way.
- **Internet.** On the RB-01 Wi-Fi there is internet only with the passthrough on ([internet-passthrough.md](internet-passthrough.md)).
  Otherwise the device needs its own Wi-Fi name and password, and a page to enter them.
- **Hardware.** The ESP32-P4 has no radio of its own. On the S3 and C3, Wi-Fi shares the antenna with Bluetooth, so the traffic link of an
  RB-05 or RB-07 may suffer during the download.
- **Size.** Wi-Fi and secure HTTP make the firmware bigger. The limit is just under 2 MB on RB-11 and 3 MB on RB-02.
- It is most useful for an RB-02 installed **without** an RB-01. With an RB-01, A gives the same result with less risk.

### E. Ground only

RB-01 refuses an update while the aircraft may be flying. `notOnGround()` (`main/ahrstrim.go`) already gives the answer: ground speed
above 5 kt, airspeed above 30 kt, or a GPS fix lost while moving. A hangar with no GPS is accepted. The daemon checks it at the
start and again just before writing, and the page shows the reason. This is small work, and the first item to add.

**Status (2026-12-30): technical debt, confirmed by the owner. Not part of #309.** Today nothing refuses the update of a device while the
aircraft moves: only the confirmation says "Only on the ground". The instrument goes dark during the update. The buttons that are disabled
above 10 km/h (`otaMoving`, `plates/ota.html`) are those of RB-01's own updates, not of the devices.

A possible first step: refuse above 5 kt with a valid GPS speed, both for the matching packages and for the MANUAL list, and allow it with
the warning when there is no fix. A low ground speed does not prove "on the ground": see [helicopter-hover.md](helicopter-hover.md).

## 11. For builders

Everybody can build this. The rules are those of [rb-platform](https://github.com/xiaprojects/rb-platform): follow its
[tutorial](https://github.com/xiaprojects/rb-platform/blob/main/docs/tutorial/README.md) from start to end. This section has only what is
special here.

**Before any code.** The change has a safety impact. The function owner (`xiaprojects`) must have written the yes in the issue, and
later approves each pull request by hand. An agent does neither.

### Steps

Steps 2, 3 and 4 have one issue in `roastbeef` and one pull request each, in this order. Each is safe to merge alone. Steps 1 and 5
are reports on the RBP-010 issue in `rb-platform`.

| Step | Repository | Content | Requirements (RBP-010) | Needs |
|---|---|---|---|---|
| 1 | none | The bench measurements of §8. No code | none | an RB-02 and an RB-11 |
| 2 | `roastbeef` | The hold: `main/serialhold.go`, and `openSerialPort()` in the five openers (§4.3). No screen and no new address | -22, -24, -26, -50 | nothing |
| 3 | `roastbeef` | The engine: devices, upload, `esptool`, states, the four addresses (§4.1, 4.2, 4.4 to 4.6, §7) | -10 to -18, -28 to -48 | step 2, and the results of step 1 |
| 4 | `roastbeef` | The Remote devices panel of the OTA page, and `docs/update-remote-devices.md` as the draft for the manuals | the screen side of -10 to -18, -28, -36, -42, -46, -48 | step 3 |
| 5 | none | Bench test of the whole function with the package built by GitHub | all | step 4 |

Step 2 is a good first one: small, Go only, no hardware.

### Start

```bash
cd ~/rb-avionics/rb-platform && git pull
tools/start_work.sh https://github.com/xiaprojects/roastbeef/issues/<number of the step>
```

Comment on the issue that you take it. Then prepare the worktree as in [DEVELOPMENT.md](../../DEVELOPMENT.md), and run
`GOWORK=off make check` once before you change anything.

### Without hardware

| Part | Replace it with |
|---|---|
| The device | A pseudo-terminal, as in `main/serialinput_test.go` |
| `/sys` and `/proc` | A folder made by the test: keep the root path in a variable |
| `esptool` | A small script: keep the program name in a variable |
| The images | Any bytes made by the test. **Do not commit a real `.bin`** |
| RB-01 for the page | `test/display/rbserver.py`, with the new addresses added |

### With hardware

| You have | You can check |
|---|---|
| Any ESP32-C3 board, no sensors | Nearly everything. Build the `RB-11-C3-BENCH` image of [rb-remote-sensor](https://github.com/xiaprojects/rb-remote-sensor): it sends simulated data. Never leave it on a device for an aircraft |
| An RB-02 display | What an update erases (F2). Images are in the [rb-esp releases](https://github.com/xiaprojects/rb-esp/releases). **Write down the settings first** |
| A bench RB-01 | The whole function. Not a unit that flies today |

Write "bench: not done" if you have none. Somebody else will do it.

### Where the tests and requirements go

- `roastbeef` has its own requirements. Add `requirements/RB-HLR-FWU.md` in its format, and name the RBP one in the **Source** field. The
  numbers are reserved: `RBP-010-22` becomes `RB-HLR-FWU-220`, and so on.
- Tests carry `// Covers: RB-HLR-FWU-220`, never the RBP number. Go tests in `main/serialhold_test.go` and
  `main/firmware_test.go`, the page in `test/display/test_firmware_update.py`.
- A new requirement with no test fails `make check`. Add each requirement in the step that builds it, with its test in the same commit
  if needed.
- Step 4 also runs the existing display tests that open the OTA page: `test_controls.py`.

### Do not

- change what a port sends or how a sentence is decoded;
- stop the `stratux` service, use a shell, or pass `--force`;
- change `debian/10-stratux.rules`: the names of the ports are another subject (§3);
- build a table of device identities: RBP-008 does it (§4.1). If it is merged first, show its data;
- start anything of the roadmap (§10).

**Files where you meet others:** `main/network.go`, `main/remotesensor.go` and `main/gps.go` are also changed by RBP-008 and by the
sensor quorum ([#246](https://github.com/xiaprojects/roastbeef/issues/246)). Look at the open pull requests, and say on the issue which files you take.

### Finished when

- **built:** every test above passes, `make check` is green, and the display test numbers are in the pull request, before and after.
- **bench:** from a phone, an RB-02 and an RB-11 are updated and their data comes back; the RB-02 is set up and calibrated again; a cable pulled
  while writing is repaired with RETRY and no button; the other instruments work during all of it.
- **flown:** a normal flight after an update, with no change in the behaviour of the ports.

## 12. Simulated update of an RB-11 from RB-Cloud

A rehearsal of roadmap item A with real parts and no aircraft: a real ESP32-C3 on USB, the real RB-Cloud, the real `esptool`. Only the
flight data are simulated. First by hand (12.4), then the same cases through RB-01 (12.5).

### 12.1 Components

Checked on 2026-12-28, writing nothing to the board:

| Component | What it is | State |
|---|---|---|
| Device | ESP32-C3 rev 1.1, 4 MB, on `/dev/ttyACM0`, USB `303a:1001`, serial `44:B1:76:1A:47:B0`. Runs the flight simulator `RB-11-C3-SIM-BENCH` of `../rb-remote-sensor` (`docs/simulator.md`) | Sends its hello every 10 s: product 11, version `c0b4df6-dirty`, chip `esp32c3` |
| Package | RB-Cloud, model `RB-11`, component `C3-SIM-BENCH`, **version 1**, file `C3-SIM-BENCH-1-20261228`, 179275 bytes | Downloaded with the unit's token. Size and MD5 match the list |
| Content | One file, `RB-11-C3-SIM-BENCH-c0b4df6-dirty.bin`, 358320 bytes, a merged image for `0x0` | SHA-256 `d99918e7…fb475a5` |
| Token | `/boot/firmware/rb/rb-cloud.json` on the PC | Works. Never print it, nor a URL that contains it |
| RB-01 | `stratuxrun` on the PC, `RemoteSensorDevices` = `/dev/ttyACM0` at 115200 | `GET /devices` shows the device, `GET /updates/remote?model=RB-11` shows the package |
| `esptool` | 5.3.1 and 4.12.0, from the ESP-IDF folders | Both find the chip and restart it, without the button |

### 12.2 What this shows

| # | Fact | Consequence |
|---|---|---|
| S1 | **The board already contains version 1.** `verify-flash` of the package matches, byte for byte | Installing it now would prove nothing. The test must start from an older image (12.3) |
| S2 | The hello has the git version (`c0b4df6-dirty`). The list has a whole number (`1`) | RB-01 cannot say "update available". Question Q1 |
| S3 | The component is the image name of the hello without `RB-11-` | RB-01 can choose the package for the device by itself |
| S4 | The `.bin` in the package is called `<image>-<version>.bin`, both as in the hello | After the download RB-01 can tell what it is about to install, and recognise it in the hello afterwards. `-dirty` is not unique: two different builds can have the same name |
| S5 | `C3-GY91-GNSS-USB` version 2 has no hello in it | It cannot be the starting image, and a device that runs it is not recognised by RB-01 |
| S6 | `/updates/install` unpacks a package over `/` of the RB-01 | **Never send it an RB-11 package.** It needs its own path (12.5) |
| S7 | After a restart by `esptool` the port was again `/dev/ttyACM0` | Good for F11, but measured without writing and with no reader on the port |
| S8 | The list of RB-11 packages is the same for every unit, and contains a simulator | A simulator must never be offered to a real node. The rule of S3 prevents it. Until then the OTA page only lists it |

### 12.3 The starting image

The same simulator, built with another version text. Then the only visible change is the version, as in a real update:

```bash
cd ../rb-remote-sensor                       # with ESP-IDF v5.5.5 active
idf.py -B build/ota-start -DSDKCONFIG=build/ota-start/sdkconfig -DIDF_TARGET=esp32c3 \
       -DRS_TEMPLATE=RB-11-C3-SIM-BENCH -DRS_VERSION=ota-start build
idf.py -B build/ota-start -DSDKCONFIG=build/ota-start/sdkconfig -DIDF_TARGET=esp32c3 \
       -DRS_TEMPLATE=RB-11-C3-SIM-BENCH -DRS_VERSION=ota-start merge-bin -o "$PWD/build/ota-start.bin"
```

It stays on the PC and is not published. It is also the file to go back to before each repetition.

### 12.4 Part 1: by hand, no code in RB-01

This is step 1 of §11 for RB-11, with the image from the cloud.

| # | Step | Passed when |
|---|---|---|
| 1 | Save the settings of the device: `read-flash 0x200000 0x6000` | File of 24576 bytes |
| 2 | Write the starting image of 12.3 at `0x0` | Hello: version `ota-start` |
| 3 | Start RB-01 on the PC | `GET /devices`: available, version `ota-start` |
| 4 | Get the list, take the row whose component is the image name without `RB-11-` | One row: `C3-SIM-BENCH`, version 1 |
| 5 | Download, check size and MD5, unpack | One `.bin` and nothing else |
| 6 | Stop RB-01 (there is no hold yet, §4.3) | No process in `/proc/*/fd` has the port |
| 7 | Check that the port still has the same USB serial number, then `esptool`, command of §4.4 | Exit code 0. Record the time |
| 8 | Start RB-01 again | Within 30 s `GET /devices` shows version `c0b4df6-dirty`, same serial number and image |
| 9 | `verify-flash` with the package, and read the settings again | Image matches. Settings as before step 7; if not, find out whether the node saved them itself |

Then the faults, each starting from step 2:

| Case | Expected |
|---|---|
| One byte of the package changed | Refused at the MD5, nothing written |
| Cable pulled at about 50 % | `esptool` fails. Cable back, same command again, no button: version 1 runs |
| A file that is not firmware | Written, the device does not start. Version 1 written again repairs it, no button |
| Another program has the port open | Found before writing |
| `esptool` 4.12.0 instead of 5.3.1 | Same result, with the names of version 4 |

### 12.5 Part 2: through RB-01

**Built 2026-12-28, the smallest step** (owner: everything by hand and at the user's risk; automation and guards come later).
`main/firmware.go`, the RB-11 section of the OTA page, [RB-HLR-FWU](../../requirements/RB-HLR-FWU.md):

1. INSTALL on a row of the cloud list opens a panel. The user selects one of the configured serial devices and confirms.
2. `POST /updates/remote/install` `{model, file, device}`. RB-01 reads the list again, downloads, checks the MD5 and takes the only `.bin` out.
3. It holds the port (`remotesensor.go`, `network.go` and `gps.go` ask `serialHeld()`), waits until no process has it open, runs `esptool`, and gives the port back.
4. The page shows the step and the result from `GET /updates/remote/status`.

Run on the PC with the parts of 12.1, `esptool` 5.3.1: from the simulator to `C3-GY91-GNSS-USB` version 2 (the hello stops) and back to `C3-SIM-BENCH`
version 1 (the hello returns). About 3 s each, 2 s of them in `esptool`. Afterwards `verify-flash` matched and the settings were unchanged. So the starting image of
12.3 is needed only to see a version change.

**Not checked, by decision:** the package against the device, ground or flight, the USB serial number, the return of the device. "done" is the word of `esptool`.

**Not tried:** a Raspberry Pi, `esptool` 4 through RB-01, a cable pulled, a device on `/dev/serialout_nmea0`. If RB-01 reads the RB-11 as its GPS (F10), the
install stops with "in use by stratuxrun" and writes nothing.

What to add next, in any order. The first point replaces the address above when the upload of §4.2 is built:

- **`POST /firmware/cloud`** with `{device, file}` gives the same answer as `POST /firmware/image`, so flash, status and RETRY of §7 do not change.
- The daemon reads the list again and takes the MD5 and the size from there, not from the browser. `file` must be a row of that list.
- The row must belong to the image name in the hello of that device (S3). A device with no recent hello gets no cloud package: use the
  upload of §4.2, where D2 stays as decided.
- The package must contain exactly one regular file, ending in `.bin`, at most 16 MB when unpacked. It is read as a stream into the folder of
  §4.2: no name from the package becomes a path.
- After the update the page compares the new hello with the name of the `.bin` (S4), and shows the old and the new version.

Automatic tests: a false RB-Cloud (`httptest`), the simulated node `rb11_sim --flight` on a pseudo-terminal, and a false `esptool`. Cases: wrong MD5,
two files, a path with `../`, a file not in the list, the package of another image, no hello. No real token and no real `.bin` in the repository.

Then repeat 12.4 from the OTA page. RB-01 is not stopped this time: the other data must continue during the whole update.

### 12.6 Not covered

An RB-11 with real sensors and its calibration, the USB hub and the long cable of an aircraft, a Raspberry Pi, and every RB-02. The simulator sends a
false position: never connect it to an RB-01 that is going to fly.

### 12.7 Questions for the owner

| # | Question | Proposal |
|---|---|---|
| Q1 | How does RB-01 know that the cloud version is newer? | Build the published images with the package number as version, so the hello says `1` and RB-01 can compare it. No change in RB-Cloud |
| Q2 | May a package be built from a modified tree (`-dirty`)? | Only simulators. A published image for an aircraft comes from a commit |
| Q3 | Does the simulator stay in the public list after the test? | Remove it, or keep it only if S3 is built first |

### 12.8 AUTO and MANUAL

**Built 2026-12-30, part 1 of #309** (owner, 2026-12-30). `main/firmwarematch.go`, the "Device Updates" section of the OTA page,
[RB-HLR-FWU](../../requirements/RB-HLR-FWU.md) -560 to -720. RB-01 never starts an update by itself.

- **AUTO**, shown first: for each device the packages with the same image name and a higher number, or why there is none.
- **MANUAL**, behind a button: every package of RB-02, 04, 05, 07, 09 and 11, for any device, with a warning.
- Q1 is answered: a version `N.N.N` is a number, `1.7.4` = 174. A build with another version has no match.
- The daemon compares again at the install, unless it was asked for in MANUAL.

**Not built yet:** the hello is not compared after the update (RBP-010-32): "done" is still the word of `esptool`.

### 12.9 The settings are kept

**Built 2026-12-30, part 2 of #309**, seen on a real RB-11 (§12.10), not on an RB-02. `main/firmwaresettings.go`, RB-HLR-FWU-300.

The settings and the compass calibration are in the `nvs` partition. An RB-02 family image covers it (0x9000 to 0xF000) and used to erase it.
An RB-11 image ends before it (0x200000).

1. RB-01 finds the partition in the table inside the image, at 0x8000, and reads the table of the device with `read_flash`.
2. Same place in both: `write_flash` gets the image in pieces around it, with the right address for each.
3. No table, a damaged one, or another place: nothing is written and the page asks. ERASE AND INSTALL writes the whole image.

`esptool` runs twice, so the device restarts once more, before the write. **On the bench, on an RB-02 and an RB-11:** read the settings
before and after an update (`read_flash 0x9000 0x6000`, or `0x200000 0x6000`) and compare them, and check that the second start of `esptool`
finds the device.

### 12.10 Bench, 2026-12-30: a real RB-11

RB-01's daemon and OTA page on a PC, a real ESP32-C3 on its USB port with the simulator image `RB-11-C3-SIM-BENCH`, a simulated RB-Cloud on the same PC.

| Step | Seen |
|---|---|
| The image on the board has the version `c0b4df6-dirty` | AUTO offers nothing and says that the version cannot be compared |
| MANUAL, 0.0.1, `esptool` 4.12 | the page warns; written and verified in 2 s; RB-01 reads 0.0.1 from the board 10 s later |
| AUTO | offers 0.0.2 only |
| 0.0.2, `esptool` 5.3.1 | written and verified in 2 s; RB-01 reads 0.0.2 at once; AUTO then says "No newer firmware" |
| MANUAL, the first image again | the same; its digest in the flash is right (`verify_flash`) |

- **The settings are kept:** `read_flash 0x200000 0x6000` before the first and after the third install: the same bytes.
- **The second start of `esptool` finds the device**, and the board starts the new firmware by itself. No cable was pulled.
- The page can show the old version for some seconds after "done", until the next hello and the next reading of the list.
- A read of the whole image (`read_flash`, 358 kB, 4.12) failed twice on this USB port, and the board stayed silent until the next reset by `esptool`. RB-01 reads
  only 3 kB, which worked each time. `verify_flash` worked too.

**Not seen:** a Raspberry Pi, the real RB-Cloud, a USB hub or a long cable, a cable pulled during the write, an RB-02 (its settings are inside the image), an RB-11 with
real sensors.
