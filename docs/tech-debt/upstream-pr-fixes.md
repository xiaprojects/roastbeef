# Four fixes taken from the open Stratux pull requests

Status (2026-12-25): **to do as soon as possible, nothing built** (same on 2026-12-29:
all four problems are still in the code). The 10 pull requests open on
`stratux/stratux` were read against this tree on 2026-12-25. None is merged as a whole. Four small
pieces are worth porting by hand, in this order:

| # | Fix | From | Why | Evidence |
|---|---|---|---|---|
| 1 | Skip empty lines from Ping and Pong | [#479](https://github.com/stratux/stratux/pull/479) | One blank line stops the daemon | Read in the code |
| 2 | Save `stratux.conf` safely | [#467](https://github.com/stratux/stratux/pull/467) | A power cut or an invalid value can lose all settings | Read in the code; the invalid value checked with a small program |
| 3 | Ignore SoftRF query echoes | [#436](https://github.com/stratux/stratux/pull/436) | `?` is stored as a real value | Reported upstream; no SoftRF configuration line in our logs |
| 4 | BLE write channel for XCSoar | [#481](https://github.com/stratux/stratux/pull/481) | XCSoar needs it to connect | Reported upstream; not tried here |

The four are independent: one commit each, any of them can wait without blocking the others. The
upstream patches for 1 to 4 do not apply to this tree, so write the change, do not cherry-pick.

## 1. Empty lines from Ping and Pong

**Problem.** `pingSerialReader` (`main/ping.go`) trims each line and then reads `s[0]`. On a blank
line `s` is empty and the index panics. The goroutine has no `recover`, so the whole daemon stops:
traffic, GPS and attitude with it. `pongSerialReader` (`main/pong.go`) has the same code; the
upstream pull request fixes Ping only.

**Change.** In both readers, right after `strings.TrimSpace`:

```go
if len(s) == 0 {
	continue
}
```

In the Pong reader also check the `'` branch: it reads `report[1]`, which exists because the line
starts with `'`. No change needed there.

**Do not take** the rest of #479. It links `/dev/E80` to `ttyAMA0`, which is the GPS port on RB-01
(`rb-prestart.sh` links it to `/dev/ublox8`), and moves the `dump1090` submodule to a personal fork.

**Done when**
- A test feeds each reader an empty line, a line of spaces and then a valid line: no panic, and the
  valid line is still handled. Use a pseudo-terminal as `serialinput_test.go` does, or move the
  handling of one line into a function and test that.

## 2. Safe save of `stratux.conf`

**Problem.** `saveSettings` (`main/gen_gdl90.go`) opens the live file with `O_TRUNC` and then writes
it. Four ways to lose the settings:

1. **Power cut** between the truncation and the end of the write: the file is empty or cut.
2. **Invalid value.** The error of `json.MarshalIndent` is ignored. JSON has no NaN or infinity, so
   one such value in a float setting returns no bytes, and an empty file is written.
3. **Write error**, for example a full partition: the errors of `Write` and `Sync` are ignored, and
   the log still says `wrote settings.`
4. **Two saves at once.** It is called from HTTP handlers, the radio, the sensors, Pong and the
   serial code, with no lock of its own.

At the next start `readSettings` cannot parse the file and continues on the defaults: sensor
mounting, calibrations, ownship address and outputs are gone. The next save makes that permanent.

**Change**
1. Take a new mutex, used only by `saveSettings`.
2. Marshal first. On an error, report it and leave the file alone.
3. Write `stratux.conf.tmp` **in the same directory**, `Sync`, `Close`, checking every error. On an
   error remove the temporary file and leave the old one alone.
4. `os.Rename` it over `stratux.conf`, then `Sync` the directory.
5. Release the mutex, then report: `addSingleSystemErrorf("save-settings", ...)` on a failure,
   `removeSingleSystemError("save-settings")` and the log line on success. Today the error stays
   after a later save works.

`writeFileAtomicFrom` in #467 is a good model for steps 3 and 4.

**Limits, to keep in the code comment**
- `/boot/firmware` is FAT, which has no journal. The rename makes the dangerous moment much shorter;
  it does not remove it.
- The mutex protects the file, not `globalSettings`. A map changed during the marshal is an existing
  hazard and stays open.
- A `~/.stratux.conf` that is a symbolic link on a development machine is replaced by a plain file.

**Do not take** the read-only boot partition of #467 now. First list everything on the RB image that
writes to `/boot/firmware`; the review of that pull request also has open points.

**Done when** tests on a temporary `configLocation` show that:
- a save followed by `readSettings` gives the same settings back, and no `.tmp` is left;
- with a NaN in a float setting, the old file is unchanged byte for byte and the error is raised;
- with a temporary file that cannot be created, the same (make `stratux.conf.tmp` a directory, so
  the test also works as root);
- a good save after a failed one clears the error;
- saves from several goroutines leave a file that parses (run with `-race`).

On the bench: change a setting, cut the power within a few seconds, repeat 20 times. The unit must
come up with the old or the new value every time, never the defaults.

## 3. SoftRF query echoes

**Problem.** `requestTrackerConfig` (`main/tracker.go`) asks for each value with
`$PSRFS,0,<key>,?`. The upstream review says SoftRF echoes these lines. `onNmea` takes any `$PSRFS`
as an answer, so an echo would:
- set `OGNAddr` to `?`, `OGNAddrType` to 0 (random) and the aircraft type to the mapping of 0, until
  the real answer arrives, or for good if it does not;
- count towards the 5 keys of `isConfigRead`, so the configuration looks read when it is not;
- make `writeInitialConfig` see `nmea_g` as different from `0F`, and send a write and a save that
  are not needed.

`onNmea` also reads `nmea[2]` and `nmea[3]` without checking the length. A short `$PSRFS` with a
valid checksum panics, and the GPS reader has no `recover`.

**Change.** At the top of the `PSRFS` branch:

```go
if len(nmea) < 4 {
	return false
}
key, value := nmea[2], nmea[3]
if value == "?" {
	return true // our own query, echoed
}
```

**Do not take** the radio settings of #436 (protocol, band, power, stealth) yet. That version can
start a `softrf` program that the image does not ship, and its review reports a crash on malformed
lines from it.

**Done when**
- A test sends the five echoes: `globalSettings` is unchanged and `isConfigRead` is false. The five
  real answers then set the values and make it true. A two-field `$PSRFS` does not panic.
- On the bench with the T-Beam or T-Echo, the log is checked for `Received SoftRF config ...=?`
  **before** the fix. This settles whether our firmware echoes. The fix is harmless if it does not.

## 4. BLE write channel for XCSoar

**Problem.** The Nordic UART service has two characteristics: `6E400003-...` (we send) and
`6E400002-...` (the app sends). `initBluetooth` (`main/network.go`) creates one characteristic per
service, so `6E400002` is missing. According to #481, XCSoar needs it.

**Change**
1. When the service is `6E400001-B5A3-F393-E0A9-E50E24DCCA9E`, add `6E400002-B5A3-F393-E0A9-E50E24DCCA9E`
   with write and write-without-response. Compare the parsed UUIDs, not the text: the setting may be
   in lower case, and #481 compares the text.
2. Give it **no** `WriteEvent`: data is accepted and dropped. The Bluetooth library accepts a
   characteristic with neither a handler nor a `Handle`.
3. Leave the existing characteristics, their flags and the handler on output 0 as they are.
4. Build the list of characteristics in a function of its own, so it can be tested without a
   Bluetooth adapter.

**Why the data is dropped at first.** `bleRemoteWriteCommand` treats each write as one whole NMEA
sentence, and BLE may split a sentence over several writes. It can also engage the autopilot
(`$GPRMB`) and change the radio (`$PGRMC`), and today it runs only when `BleParser_Enabled` is on.
Using the new channel for commands is a separate step. It needs a line buffer, the same switch and
the echo protection of `isNmeaLoopBack`.

**Done when**
- A test checks the list: Nordic service in upper and lower case has both characteristics, `FFE0`
  has only its own, and the new one has no handler.
- XCSoar on a real device connects and shows position and traffic.
- An app that already works over BLE still works: a device may have cached the old service list, so
  also try it after forgetting and pairing again.

## Finishing

`make check` green for each commit. The code is not flight-tested until a flight says so.
Update this file as each fix lands, and remove it when the four are done.

## The other pull requests

| PR | Decision |
|---|---|
| [#472](https://github.com/stratux/stratux/pull/472) Wi-Fi channel in AP+Client mode | Already here (`db61af4c`) |
| [#455](https://github.com/stratux/stratux/pull/455) GNSS page | Already ported on 2026-12-06 (`4a42b4e9`) |
| [#447](https://github.com/stratux/stratux/pull/447) IMU at 0x69 | Not needed: `initIMU` already tries both addresses |
| [#446](https://github.com/stratux/stratux/pull/446) UDP broadcast | Wait: it drops static-IP clients outside the Wi-Fi network |
| [#401](https://github.com/stratux/stratux/pull/401) Full-screen map | Optional: old web map only, not RB-01 |
| [#391](https://github.com/stratux/stratux/pull/391) Stratux map | No: stalled, contains compiled binaries |
