# KRT2: RB writes to the radio but never listens

Five improvements to the KRT2 support (`Driver: "SERIAL"`):

1. A serial reader thread that receives the radio's state and updates RB.
2. A KRT2 addon to change all the radio's parameters.
3. Support for all the KRT2 commands.
4. VOL and SQ sync from the current radio plate.
5. How VOX is handled in the UI.

A first part of section 1, the receive side, is built (2026-12-01, uncommitted). It has
not been tried on a radio. See [Status](#status) for what is done and what is still to do.

## Today
| Topic | Behaviour | Where |
|---|---|---|
| Transmit | `U` and `R` (frequency and name) and `O`/`o` (DUAL). The result is that of the write: no ACK or NAK is read | `main/radio.go`, `radioSerialSetFrequency`, `radioSerialSetDual` |
| Swap | `C` is in the header comment and not built. SWITCH FREQ. posts both frequencies, so they are sent as `U` and `R` | `web/RB-01/plates/js/radio.js`, `switchFreq` |
| Receive | Read and parsed since 2026-12-01: see [Status](#status). A change is stored and broadcast on `/radio/ws`. The radio sends its panel changes only on an active connection, which RB does not open yet. The next POST can still send the old value back | `main/radio_krt2.go` |
| Keep-alive | The radio's `S` query is not answered. `radioThread` has a disabled `radioSerialSetDual` call in its place, with a comment that only the write line is connected | `main/radio.go`, `radioThread` |
| VOL, SQ | SDR only. A change posted for a `SERIAL` radio is refused with the alert "Radio Volume Set fail" or "Radio Squelch Set fail", and the plate has no sliders for it | `radioSdrCommand`, `plates/radio.html` |
| VOX and the rest | No field, no command, no UI | |
| Port | `SERIAL`: the reader closes the port on a read error or when the device disappears, and `radioThread` opens it again. `NMEA` with a `Path`: opened once and never reopened. The `defer` in the loop is removed | `radioThread`, `krt2ReaderThread` |

`ParsePMRRCCompact` (`main/autopilotudp.go`) reads `$PGRMC`/`$PMRRC` from UDP and BLE.
That is the NMEA path, not the KRT2 binary protocol.

**Related bug, to fix first.** With `Driver: "NMEA"` and a `Path`, `radioSetFrequency`
and `radioSetDual` test `thisRadio.serialPort` but write to `serialPort`, the global
**GPS** port of `main/gps.go`. The radio gets nothing and the GPS port gets the sentence.

## Protocol sources
| Document | Notes |
|---|---|
| [TQ "KRT2 Series Remote RS232 Protocol" Rev. 002, 2020-12-07](https://aeroplaying.uk/I/+/KRT2/+/KRT2_Series_RS232_Protocol_Rev.002.pdf) | Newer, the base for this document. Third-party host |
| [AIRplus "Remote interface for KRT2" V11, 2012-04-15](https://aeroplaying.uk/I/+/KRT2/+/Remote_control_Interface_V12.pdf) | Older (the file name says V12, the pages say Version 11). Adds service commands. Third-party host |
| [TQ KRT2 Operation and Installation Manual, Rev. 0101](https://www.tq-group.com/filedownloads/files/products/general_aviation/manuals/KRT2/en/TQ-KRT2-Manual-Englisch-2018.pdf) | Official. Meaning and range of each setting, pinout |

Before relying on the two protocol documents, ask TQ for the current one, and record the
firmware version of the radio under test.

Line: 9600 baud, 8 data bits, no parity, no handshake. Rev. 002 prints "Stop bits none",
V11 does not give them, and `radio.go` uses 1.

## Commands (Rev. 002)
`STX` is 0x02. Values are binary bytes, class codes are ASCII. `<kHz>` is the channel
number, the displayed kHz divided by 5 (0 to 198; 4, 9, 14, 19 and so on are not used).
`<MHz>` is 118 to 136 in this document, while the radio's band goes to 137.975: check the
upper edge. Names are 8 characters.

### Both directions
| Setting | Bytes after STX | Range | Checksum | Reply | RB today |
|---|---|---|---|---|---|
| Exchange active and standby | `C` | | | ACK | no |
| Active frequency and name | `U` MHz kHz name[8] chk | | MHz XOR kHz | ACK/NAK | sends |
| Standby frequency and name | `R` MHz kHz name[8] chk | | MHz XOR kHz | ACK/NAK | sends |
| Store a memory channel | `Z` MHz kHz name[8] slot chk | slot 0 to 99 | MHz XOR kHz | ACK/NAK | no |
| VOL, SQ, VOX, always together | `A` vol sq vox chk | VOL 1 to 20, SQ 1 to 10, VOX 1 to 10 | SQ + VOX | ACK/NAK | no |
| PTT selection | `2` value | 0 pilot, 1 copilot, 2 both | | ACK/NAK | no |
| Intercom volume (INT) | `3` value | 1 to 9 | | ACK/NAK | no |
| External audio (EXT) | `4` value | 0 to 9, 0 is off | | ACK/NAK | no |
| Sidetone (SIT) | `1` value | 1 to 9 | | ACK/NAK | no |
| 8.33 kHz spacing | `8` | | | none | no |
| 25 kHz spacing | `6` | | | none | no |

### To the radio only, with the remote connection active
| Setting | Bytes after STX | Range | Reply | RB today |
|---|---|---|---|---|
| Microphone gain, pilot and copilot | `I` value | 1 to 11 | ACK/NAK | no |
| Microphone gain, copilot only | `J` value | 1 to 11 | ACK/NAK | no |
| Next memory channel to standby | `W` | | ACK/NAK | no |
| Previous memory channel to standby | `w` | | ACK/NAK | no |
| DUAL on, off | `O`, `o` | | none | sends |

ACK is 0x06, NAK is 0x15.

### Reports from the radio (STX and one letter)
| Letter | Meaning | Cleared by |
|---|---|---|
| `B` | Low battery | `D` |
| `J` | Receiving | `V` (RX), `Y` |
| `K` | Transmitting | `Y` (RX, TX or DUAL RX) |
| `L` | Transmit time-out, stuck microphone | not stated, check |
| `O` | DUAL on | `o` |
| `M`, `m` | DUAL receiving on the active, standby side | `Y` |
| `a` to `h` | ADC, antenna VSWR, FPAA, synthesizer, PLL, blocked keys, I2C bus, antenna switch | `F` (all errors) |

### The connection
- The radio sends a bare `S` (0x53, no STX) every few seconds. Any ASCII character sent
  back **within 60 ms** makes the connection active, and the radio shows a yellow `r`.
- Without it, the radio still takes some commands (Rev. 002 does not say which), but
  **does not send the changes made on its own panel**.
- Right after the connection becomes active, the radio sends its state once: active
  frequency, VOL/SQ/VOX with the microphone selection, PTT, INT, EXT and SIT. The list
  does **not** include the standby frequency, DUAL, the spacing or the microphone gain.
- The host may also query the radio with `S` in the same way.

### The documents disagree
The same letter can mean different things by document, direction or mode. Confirm each
against a capture from the radio before coding it.

| Letter | Rev. 002 | V11 |
|---|---|---|
| `C` | Exchange, no data | From the radio, a long "initialize" message with MHz, kHz, VOL, SQ, VOX, RX and device bytes. To the radio, an exchange followed by frequency, name and checksum |
| `R` | Standby frequency and name | "Set frequency on active side", without a name |
| `U` | Active frequency and name | Also described as exchange, and as the passive side |
| `E`, `F`, `W` | `F` clears all errors, `W` calls a memory channel | From the radio: `E` RX PLL error, `F` releases it, `W` TX PLL error |
| `J` | From the radio: receiving. To the radio: copilot microphone gain | Same |

V11 also has `N` ("send all current values"). It would solve the missing state after a
restart of RB, if the firmware still accepts it: test it.

### Never send
The V11 service and factory commands are **out of scope**, and "all the commands" does not
include them: `Q` (service mode), `T` and `S` after STX (transmitter on and off), `M`,
`B`, `X`, `Y` (modulation, TX bias, TX frequency calibration) and `H` (writes the device
identity to EEPROM). The KRT2 is a certified transmitter: RB must not key it or change
its calibration. The read-only queries `P` (device identity) and `G` (AGC and transmitter
values) have no use for the pilot. Build frames from a fixed list of allowed class codes,
with a test that no other code can be written. The bare `S` reply to the keep-alive is a
different thing from `STX S`.

## 1. Serial reader thread

**Wiring first.** The comment in `radioThread` says only the write line is connected. The
radio's transmit line has to reach the receive input of the adapter, at RS232 levels
(connector pinout: manual, figures 7 to 10). If a KRT2-RC remote is installed, it already
uses this port: decide whether RB and the remote can be fitted together. As far as these
documents go, they cannot share it.

Design:
- One goroutine per open `SERIAL` port, started by `radioThread` when it opens the port.
  A read or write error closes the port, ends the goroutine and lets `radioThread` open it
  again.
- A byte-by-byte state machine, because messages have no common length and no end marker:
  `STX`, class code, then the length of that code. A bare `S` is the keep-alive only
  **outside** a frame, as a channel name may contain an `S`. Check the checksum, give up
  on an incomplete frame after a short timeout, and resynchronise on the next `STX`.
- **The 60 ms reply is written by the reader at once.** It must not wait for
  `radioDataMutex`: `handleRadioPost` holds it across 250 ms sleeps.
- One writer per port, with its own lock, so a reply cannot land inside a frame. One
  command in flight, waiting for ACK or NAK with a timeout. A NAK or a timeout raises
  `EVENT_TYPE_RADIO_COMMAND_NOT_OK`. `O`, `o`, `8` and `6` have no reply.
- **A received value never goes back to the radio.** The reader stores it directly, not
  through the `radioSet...` functions, then calls `radioUpdate.Send`, which the plate
  already listens to (`services/serviceradio.js`).
- **The radio is the master.** At boot RB sends no stored value. It shows what the radio
  reports, and a value not yet received is shown as unknown.
- A POST must carry only what the pilot changed. `radioApply` posts both frequencies,
  both names, DUAL and the switch every time: a plate that missed a change made on the
  radio would undo it.
- Debounce the saving of `stratux.conf`: turning a knob on the radio sends a stream of
  messages.
- Take `radioDataMutex` for every access to `radioData` from the new code, and fix the
  accesses without it that the same data goes through (`radioThread`,
  `main/autopilotudp.go`).

Data model: `globalSettings.Radio` is saved to `stratux.conf`. Settings belong in
`RadioStatus` (VOX, INT, EXT, SIT, PTT, spacing, microphone gain). Live state (connected,
RX, TX, time-out, low battery, error flags, DUAL side, which values are known) belongs in
a part that is **not** saved, and is cleared when the connection is lost. Rev. 002 says the
radio repeats `S` "every few seconds", V11 and the manual say every minute: measure it
before choosing the timeout.

This also answers, for the KRT2, [radio-active-status.md](radio-active-status.md): the
plate can show connected, RX and TX from the radio itself. ACTIVE stays RB's own switch,
as the protocol has no command to turn the radio on or off.

Show `L` (stuck microphone) and the `a` to `h` errors as alerts: a stuck transmitter
blocks the frequency. Show `B` on the plate.

## 2. KRT2 addon

New files `web/RB-01/addons/krt2.html`, `addons/js/krt2.js` (controller `Krt2Ctrl`) and
`addons/krt2.css`. `/addons` lists every `.html` there, so no registration is needed.

"Similar" is taken here to mean two things: the same items, names and ranges as the
radio's own audio menu, so a KRT2 pilot recognises them, with the look and the controls
of the RB-01 Settings addon. It is not a picture of the radio's front panel.

| Section | Items |
|---|---|
| Header, always visible | Connected or not, RX, TX, BAT, errors, active frequency |
| Audio | VOL, SQ, INT, EXT (0 shown as OFF), SIT |
| Intercom | VOX (see section 5), PTT: pilot, copilot, both |
| Frequencies | Swap, DUAL, memory next and previous, store standby to a slot 0 to 99 |
| Setup | 8.33 / 25 kHz spacing, microphone gain pilot and copilot |

- Not covered by the protocol, so not in the addon: display brightness and contrast,
  battery voltage, microphone AUTO setup, menu lock, erasing the memory list. The manual
  says the KRT2-RC sets brightness and contrast, but neither protocol document gives a
  command: ask TQ.
- Storing a memory channel overwrites the radio's memory and cannot be read back first
  without moving the standby: ask for confirmation, naming the slot and the frequency.
- Setup items change how the radio behaves for the next flight: keep them in their own
  section, with a confirmation for spacing.
- Microphone gain is not in the state the radio sends, so show it as unknown. `I` sets
  both sides: to change only the pilot's, RB must send `I` then `J` with the copilot
  value, which it may not know. Require both values from the user before sending.
- Spacing has no acknowledgement: do not show it as confirmed.
- Disconnected: every control is disabled, with the reason on screen.
- Every control is a knob stop (`data-keypad`,
  [keypad-page-navigation.md](keypad-page-navigation.md)). It has to fit all the panels,
  the round 480x480 included, clear of the FAB zones.
- With no `SERIAL` radio configured, the addon says so. With more than one radio, it acts
  on the `SERIAL` one, whichever is ACTIVE.

API: extend `GET` and `POST /radio/{index}` with the new fields. As for VOL and SQ today,
a field left out of a POST keeps its value and only a change is sent. "Absent" needs its
own marker, because 0 is a real value for EXT and PTT. Actions that are not values
(swap, memory next, previous, store) need an explicit field such as `Action`, because the
current handler reads the last part of the URL as the radio index. Update
`docs/http-api.md`.

## 3. All the commands

| Step | Commands |
|---|---|
| a | Keep-alive, reader, reports, ACK/NAK |
| b | `U`, `R` checked against ACK/NAK, `C` for swap, `O`/`o` |
| c | `A` (VOL, SQ, VOX) |
| d | `1`, `2`, `3`, `4` |
| e | `W`, `w`, `Z` |
| f | `8`, `6`, `I`, `J` |

- Swap sends `C` once, instead of rewriting both frequencies. A lost or repeated `C`
  leaves RB and the radio swapped, so correct the plate from what the radio reports.
- Validate before sending: MHz range, channel number (not 4, 9, 14, ...), name cut or
  padded to 8 printable ASCII characters. `radioSerialSetFrequency` checks only that the
  text parses.
- The `NMEA` driver stays as it is, apart from the bug above. These commands exist only
  in the binary protocol.

## 4. VOL and SQ on the radio plate

Reuse the two sliders the SDR has, for `SERIAL` too:

| | SDR | KRT2 |
|---|---|---|
| VOL | 0 to 100 in steps of 10, 0 turns the radio off | 1 to 20, no off position |
| SQ | 0 to 10 dB, 0 shown as OPEN | 1 to 10, 1 is squelch off, shown as OPEN. DUAL needs 2 or more |
| Source of the value shown | `sdrradiovolumeactive`, `sdrradiosquelchactive` | The radio's `A` message, or a command it acknowledged |

- Keep the radio's own numbers in `VolumeLevel` and `SquelchLevel`, and no scaling to
  0 to 100: the screen of RB and the screen of the radio must show the same number. Ranges
  therefore go by driver, in the plate and in the validation (today 0 to 100 for all).
- The rule "VOL 0 sets `Enabled` false" stays SDR only.
- **`A` writes VOL, SQ and VOX together.** RB may send it only when it knows all three
  from this radio, and fills the two unchanged ones with their last known values.
  Otherwise it would silently overwrite the pilot's VOX. Until then the sliders are
  disabled and show `--`.
- The 0 in every existing `stratux.conf` means never set. Never send it, never restore
  levels at boot.
- If RB restarts while the radio still holds the connection active, the one-time state is
  not sent again. Then the values stay unknown until a change on the radio, unless `N`
  (V11) works or dropping the connection makes the radio send them again: test both. No
  default values in the meantime.
- While a slider is being moved, ignore reports for a short time, as the plate does today
  with `RADIO_LEVEL_HOLD_MS`. Send on release or after the debounce, one `A` at a time.
- A change on the radio's knob moves the slider.
- 20 volume steps against 11 cells for the SDR: check the track on all panels.

## 5. VOX in the UI

What it is (manual 4.4.3 and 4.4.4): the voice level that opens the **intercom**, 1 to 10.
The higher the value, the louder one must speak. It has nothing to do with receiver
squelch, which does not affect the intercom.

| Value | Effect |
|---|---|
| 1 | VOX permanently triggered: used with an external intercom switch (manual intercom, connector pin 12), shown as `e` on the radio when the switch is open. The manual says this mode needs EXT at 0 |
| 2 to 9 | Voice operated, higher is less sensitive |
| 10 | Intercom off: for loudspeaker installations and gliders. In microphone AUTO mode the radio also sets 10 by itself when it detects a dynamic microphone |

The two ends are modes, not levels. A plain 1 to 10 slider hides this: one step too far
turns the crew intercom off, or opens it for good with all the cockpit noise.

Proposal:
- **Name** it INTERCOM VOX, never "squelch", although Rev. 002 calls it "intercom
  squelch". Next to SQ that name would be misread.
- **Place** it in the Intercom section of the KRT2 addon, not on the radio plate. It is
  set for the headsets and the cockpit noise, not for each call. The plate keeps VOL and
  SQ, and has no room to spare on the 480x480 panel.
- **Control**: large `-` and `+` buttons that move through 2 to 9 and stop at both ends,
  with the number as on the radio and the words "more sensitive" and "needs louder voice"
  at the two sides.
- **Two separate buttons** for the modes: `INTERCOM OFF` (10) and `OPEN / EXT. SWITCH`
  (1), each lit when selected. Leaving a mode returns to the last value from 2 to 9 that
  the radio reported; with none known, the buttons `-` and `+` start from 5.
  That 5 is a proposal, not a TQ default, and applies only to this deliberate press.
- **Knob**: turning in edit mode covers 2 to 9 only. The two modes are their own TAP
  stops, so turning the knob too far cannot cut the intercom.
- **Feedback**: show only what the radio reported or acknowledged, and `--` when unknown.
  Show why the value is 10 only if known: the protocol does not report AUTO mode or the
  `v` and `e` flags.
- **No microphone level bar**: the protocol sends none. The pilot adjusts by ear, engine
  running: raise VOX until the cockpit noise no longer opens the intercom, then check that
  a normal voice still does. Put this sentence on the screen.
- **No automatic VOX** from RPM or flight phase, and no restore at boot: a wrong guess
  silences the intercom without warning.
- A change on the radio's own menu updates the screen.

To decide (owner):
1. Whether VOX also needs a shortcut on the radio plate for flight. Recommended: no, until
   a flight shows it is needed.
2. Whether OFF needs a second TAP to confirm. Recommended: no. It is a separate button,
   and the same button takes it back.

## Status
Built on 2026-12-01, uncommitted, not tried on a radio. The frames come from Rev. 002, not
from a capture.

### Done
| Item | Where |
|---|---|
| One reader goroutine per open `SERIAL` port, started by `radioThread`. The port has a 100 ms read time-out. A read error or a missing device file closes the port and clears `serialPort` and the live state, so the port is opened again | `krt2ReaderThread`, `krt2Read`, `krt2Closed` |
| Byte-by-byte parser: STX, class code, length of that code. Checksums for `U`, `R`, `Z`, `A`, range checks for every value, printable names. Bare `S`, ACK and NAK are recognised only outside a frame. A frame is dropped after a 100 ms gap. After a bad frame, the bytes after its STX are parsed again | `krt2Parser` |
| Stored in `RadioStatus`: `U`, `R` (frequency and name), `C` (swap), `A` (`VolumeLevel`, `SquelchLevel` with the radio's own numbers, new `Vox`), `1` `2` `3` `4` (new `Sidetone`, `Ptt`, `Intercom`, `ExtAudio`), `8` `6` (new `Spacing833`), `O` `o` (`Dual`). The new fields are pointers: `nil` is not known yet. They are cleared at start, as the radio is the master | `krt2Apply` |
| Live state in the new `RadioStatus.Serial`: port open, last message, last keep-alive, last ACK, last NAK, RX (`J`/`V`/`Y`), TX (`K`/`Y`), DUAL side (`M`, `m`), stuck microphone (`L`, held until `F`), low battery (`B`/`D`), errors `a` to `h` (until `F`). `nil` while the port is closed | `RadioSerialState` |
| A change is broadcast on `/radio/ws` as after a POST. Keep-alive, ACK and NAK update the live state without a broadcast. A received value is never sent back to the radio | `krt2Handle` |
| A changed setting saves `stratux.conf` 3 s after the last change. Live reports do not save it | `radioSaveIfDue` |
| A POST cannot write the new fields: they are cleared from the decoded copy, as `Record` is | `handleRadioPost` |
| Tests: every message, the stream split at every position, `S` inside a name, noise, 18 kinds of bad frame, a frame inside a bad one, the time-out, store, broadcast, debounce, POST, reader stop. Checked once by hand on a pseudo-terminal, which is not kept as a test | `main/radio_krt2_test.go` |

Not parsed: `E` and `W` (the documents disagree), the V11 long `C`, `N`, and every
service code. They are counted as dropped. A Rev. 002 `C` is applied as a swap, so a radio
that sends the V11 long `C` swaps the frequencies on RB and the bytes after it are dropped
as noise.

### Still to do
- **Wiring and capture** (order of work, step 2), then check the parser against the
  capture: the table of disagreements, the keep-alive period, the firmware version.
- **Keep-alive reply.** The `S` is recorded but not answered, so the connection never
  becomes active: per Rev. 002 the radio does not send its panel changes and shows no
  `r`. The owner's radio may behave differently (the comment in `radioThread`). The reply
  needs the one writer per port with its own lock, written by the reader without
  `radioDataMutex`.
- **The writer:** one command in flight, ACK/NAK matched to it with a time-out, and
  `EVENT_TYPE_RADIO_COMMAND_NOT_OK` on a NAK or a time-out. `radioSerialSetFrequency` and
  `radioSerialSetDual` still write without a lock and read no reply. A received ACK or NAK
  only sets `LastAck` or `LastNak`. After a bad frame, a value byte parsed again can read as
  an ACK or a NAK (VOL 21 is 0x15).
- **Connected:** `Serial.Open` says only that the port is open. Whether the radio answers,
  and the time-out for that, wait for the measured keep-alive period.
- **Not saved:** `globalSettings.Radio` is the same slice as `radioData`, so `Serial` is
  written to `stratux.conf` with the rest. It is cleared at start, so a stale value is not
  shown, but it should not be written at all.
- **Unknown levels:** `VolumeLevel` and `SquelchLevel` keep the value from `stratux.conf`
  until the first `A`. There is no marker for "not known yet" for these two.
- **Alerts** for `L` and the errors `a` to `h`, and `B` on the plate. Today they appear only
  in the JSON.
- **POST sends only what changed** (`radioApply` posts everything): a plate that missed a
  change made on the radio can still undo it.
- **Data races left:** `radioThread` and `main/autopilotudp.go` read `radioData` without
  the mutex. `requestToExit` is a plain bool, and `go test -race` reports it in the existing
  `TestRadioStartsWithTheStoredLevelToComeBackTo`.
- `docs/http-api.md`: the new fields of `GET /radio` and `/radio/ws`. The `AGENTS.md` list of
  test files: `radio_krt2_test.go`.
- A KRT2 stand-in on a pseudo-terminal kept as a test (keep-alive, one-time state, ACK,
  NAK, silence, unplug).
- Sections 2 to 5, and the GPS port bug of the `NMEA` driver.

## Order of work
1. Fix the GPS port write.
2. Wire the receive line, then capture the radio's bytes (power-up, then each knob and
   menu) without changing RB. This settles the table of disagreements, `N`, the keep-alive
   period and the firmware version.
3. Reader, keep-alive and live state (section 1).
4. VOL and SQ on the plate (section 4).
5. Addon with VOX (sections 2 and 5), adding commands in the order of section 3.

## Tests
- Go: the parser on captured bytes, split at every position, with noise, bad checksums and
  an `S` inside a name. The encoder against the sample messages of Rev. 002, except the
  checksum of the `U` sample: it prints 0xF7, but 0x77 XOR 0x82 is 0xF5. The `R`, `Z` and
  `A` sample checksums are right.
- A KRT2 stand-in on a pseudo-terminal: keep-alive, one-time state, ACK, NAK, silence,
  unplug.
- Display tests for the plate and the addon on all panels, knob included. The `/addons`
  fixture does not list every addon: add `krt2` to it.
- On the radio, on the ground with an antenna or dummy load: every command, and a check
  that nothing RB sends makes it transmit.

## Done when
- A change of frequency, VOL, SQ, VOX, INT, EXT, SIT, PTT or DUAL made on the radio shows
  in RB, and the radio shows `r`.
- Every command in the two tables of Rev. 002 can be sent from RB, and a refused or
  unanswered one raises an alert.
- Changing VOL or SQ from RB never changes VOX, and RB sends no `A` with a value it did
  not get from the radio or from the user.
- With the radio off or unplugged, RB shows it as not connected, and reconnects by itself.
- A test proves that no service or calibration command can be written to the port.
- The `SDR` and `NMEA` drivers behave as before, with the existing tests passing.
