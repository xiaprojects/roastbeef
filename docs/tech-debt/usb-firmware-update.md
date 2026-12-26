# Firmware update of RB-02 and RB-11 devices over USB

**Status:** plan, written 2026-12-25, with the owner's answers of 2026-12-25 and 26 (§9). Nothing is built.

- **The requirement** is RBP-009 in [rb-platform](https://github.com/xiaprojects/rb-platform). If this page and RBP-009 disagree, RBP-009 wins.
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

The product, software version and serial number of a running device are in its hello `$RBDSP` (RB-02 today, RB-11
with RBP-008). The identity table of [rbcmd-plan.md](rbcmd-plan.md) §3 will collect them. When it exists, the combobox shows them. Do not build a
second table here.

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

None of this is part of RBP-009: each item needs its own requirement. Suggested order: **E, C0, A, C1, B, C2, D.** E, C0, A and C1 reuse everything above.
B needs new firmware in both families. D needs B and C to be safe.

### A. Download the package with the RB-01 cloud update

The image arrives from RB-Cloud instead of a file on a phone. Steps 4 to 7 do not change.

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
   the features and the serial number; RB-01 will read it with RBP-008. Chip, exact board and pixel clock are missing, and RB-11 does not
   send it yet.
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

## 11. For builders

Everybody can build this. The rules are those of [rb-platform](https://github.com/xiaprojects/rb-platform): follow its
[tutorial](https://github.com/xiaprojects/rb-platform/blob/main/docs/tutorial/README.md) from start to end. This section has only what is
special here.

**Before any code.** The change has a safety impact. The function owner (`xiaprojects`) must have written the yes in the issue, and
later approves each pull request by hand. An agent does neither.

### Steps

Steps 2, 3 and 4 have one issue in `roastbeef` and one pull request each, in this order. Each is safe to merge alone. Steps 1 and 5
are reports on the RBP-009 issue in `rb-platform`.

| Step | Repository | Content | Requirements (RBP-009) | Needs |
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
  numbers are reserved: `RBP-009-22` becomes `RB-HLR-FWU-220`, and so on.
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
