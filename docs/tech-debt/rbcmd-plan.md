# `$RBCMD` in RB-01: implementation plan

**Status:** plan, written 2026-12-23. Nothing is built. RB-01 still skips `$RBCMD` on every
input (`TestRBCMDIsSkipped`) and sends none.

The protocol, the command classes A to G and the decisions still open are in
[rbcmd-commands.md](rbcmd-commands.md). This document is how RB-01 sends commands. Section and
class numbers such as "§7.2" or "class C" refer to that document.

## 0. What the owner decided (2026-12-23)

1. **Custom commands.** The user can send any command line, not only the ones RB-01 knows.
2. **Any configured device.** Every device mapped in the settings can be a target, not only
   the `RB-SERIAL` inputs.
3. **Easy to extend.** A new firmware command, device model or port type is added as data or
   one new file. The core does not change.

What this changes in rbcmd-commands.md:

- §5.5 said "not a free text field". There is now a free-text field next to the generated forms (§5).
- §4 offered only the ports RB-01 also reads. Now every configured port is offered, and a port
  RB-01 does not read is marked **blind**: the command goes out, but no answer can be seen.

The rest of §7 is still open: when commands may be sent, addressing, and storing the
calibration. This plan uses the proposals there as defaults. Each default is one constant or
setting, so a different decision is a one-line change. §13 lists them.

## 1. Shape

```
 Settings page ──POST /rbcmd──► rbcmdSubmit(req)
                                  1 parse and normalise         rbcmdParse
                                  2 classify                    catalogue lookup, else CUSTOM
                                  3 check the values            catalogue params; custom: syntax only
                                  4 gate                        origin × flight state × class
                                  5 build the line              [@serial,] checksum, CR LF
                                  6 write to ONE target         target registry
                                  7 journal                     daemon log, history, flight log
                                          │
                                          ▼
                                   target.write(line) ──wire──► device
                                                                  │
 port reader ── handleAttitudeSerialLine(port, line) ◄────────────┘
                     └─► rbcmdObserve(port, line): echo, $RBDIA answer, identity
```

| File | Content |
|---|---|
| `main/rbcmd.go` | parse, normalise, build, the `rbcmdSubmit()` pipeline |
| `main/rbcmd_catalogue.go` + `main/rbcmd_catalogue.json` (`go:embed`) | load, check and look up the catalogue; value validators |
| `main/rbcmd_targets.go` | the target registry and its three providers |
| `main/rbcmd_gate.go` | origin, flight state, class rules |
| `main/rbcmd_journal.go` | history ring, answer matching, device identity |
| `main/rbcmd_rest.go` | `/rbcmd/*` |
| `main/rbcmd_*_test.go` | §10 |
| `web/plates/settings.html`, `js/settings.js`, `settings-help.html` | the Device commands section |
| `requirements/RB-HLR-CMD.md` | the new requirements (§11) |

`rbcmdSubmit(req rbcmdRequest) rbcmdResult` is the one entry point. REST calls it today. A later
automatic sender (§7.1 "RB-01 by itself": `QNH` following the pilot's setting) calls the same
function with `Origin: "auto"`. The v1 allow-list for automatic commands is empty.

## 2. Targets: every configured device

### 2.1 Which settings entries are targets

| Settings entry | Write path | Protocols | Answers seen | v1 |
|---|---|---|---|---|
| `SerialOutputs[dev]`, any `Capability` | the open `clientConnections[dev]` queue, §2.3 | `RBCMD`, `NMEA` | only with `InputProtocol` 1 (parsed); otherwise blind | yes |
| `AttitudeSerialInDevice` | `attitudeSerialPort.Write`, under a new `attitudeSerialWriteMu` | `RBCMD` | yes | yes |
| `FlarmSerialInDevice` | `flarmSerialPort.Write`, under a new `flarmSerialWriteMu` | `NMEA` (`$PFLAC`, ...), `RBCMD` | yes, the FLARM reader hands each line to `rbcmdObserve` | yes |
| `GpsManualDevice` | (`gps.go` owns it and writes the UBX configuration at start) | none | none | **no**: a stray line can undo the receiver's configuration. A later UBX/`$PUBX` provider |
| `Radio[]`, `Driver` SERIAL (KRT2) | (`radio_krt2.go`) | none | none | **no**: a binary protocol with its own writer |
| `Radio[]`, SDR | none | none | none | no: not a serial port |
| UDP, TCP and BLE clients | none | none | none | **never** (rbcmd-commands.md §3) |

All three v1 ports are opened read-write already: `tarm/serial` `OpenPort` uses `O_RDWR`. No new
open is needed.

- **One path in two entries.** `AttitudeSerialInDevice` can equal a `SerialOutputs` key. That is
  one target, written through the output queue. One writer per tty keeps each line whole.
- **A closed port.** A serial output with `Capability` 0 and no input is not opened
  (`serialInputNeeded`). It is listed with the state `closed`, and a command to it is refused
  with "port closed: give it an output or an input protocol". RB-01 does not open a port just
  for a command.
- **One wire, several listeners.** A serial output wired to two devices sends the command to
  both. The `@serial` address solves that (§7.3). Until then the target list shows the warning
  for every port whose learned identity has changed between two devices.

### 2.2 The registry: the extension point

```go
// One per kind of settings entry that names a port.
type rbcmdProvider interface {
    Kind() string             // "serial-output", "rb-serial-in", "flarm-in"
    Targets() []rbcmdTarget   // a snapshot, built from the settings and the open ports
}

type rbcmdTarget struct {
    ID        string   // the device path, as in the settings: the key of the UI, the journal and the identity table
    Kind      string
    Label     string   // "Serial output /dev/serialout_nmea0 (FLARM NMEA, RB-SERIAL in)"
    Protocols []string // "RBCMD", "NMEA"
    Open      bool
    ReadBack  bool     // RB-01 reads the port, so answers can be seen
    Model     string   // §3; "" = unknown
    Serial    string   // §3; "" = unknown
    write     func(line []byte) error `json:"-"`
}

var rbcmdProviders []rbcmdProvider // each provider file appends itself in init()

// rbcmdTargets merges the providers by ID. On a duplicate path, the first provider keeps the
// write path; the order is serial-output, rb-serial-in, flarm-in.
func rbcmdTargets() []rbcmdTarget
```

A later port type (the GPS, an RB-11 over UDP, a CAN bridge) is one more provider file with
its write function. The REST layer, the gate, the journal and the UI do not change: they list
what `rbcmdTargets()` returns.

**Locking.** `globalSettings.SerialOutputs` is written with no lock by the settings handler and
`serialOutWatcher` (the note at `attitudeSerialOutputs`, `main/attitudesource.go`). The
serial-output provider reads the open ports under `netMutex` (`clientConnections`). It reads the
configured but closed ports from a copy that is refreshed where the map is written, as
`refreshAttitudeSerialOutputs()` does. That function becomes a general `refreshSerialOutputs()`
holding both lists.

### 2.3 Writing

- **Serial output.** `conn.MessageQueue().Put(rbcmdQueuePriority, rbcmdQueueMaxAge, line)`.
  - `Put` inserts by priority, and `collectMessages` concatenates whole entries, so no other
    sentence can land inside the line.
  - `rbcmdQueuePriority = -100`: ahead of everything, and past the sleeping (`prio > -10`) and
    throttled (`prio > 0`) filters of `collectMessages`.
  - `rbcmdQueueMaxAge = 2 s`: a command that is not on the wire within 2 s is dropped, not sent
    late. The transmit pacer (`serialMaxBacklog`, 250 ms) keeps that bound real on cdc-acm.
  - The queue does not report delivery, so the result is `queued`. Delivery shows in the answer
    (§7.2).
- **`AttitudeSerialInDevice`, `FlarmSerialInDevice`.** One `Write` of the whole line under the
  port's write mutex. Nothing else writes these ports today. The result is `sent`, or
  `write failed: <err>`.
- **Pacing.** At most one command per target every 250 ms (`rbcmdMinInterval`). A faster one is
  refused, not queued. RB-11 holds one line of 80 characters at a time.

## 3. Which device is on a port

RB-01 needs the device's model, for the commands it offers, and its serial number, for `F`
commands and later for `@serial`.

1. **Learned.** At boot RB-11 sends `$RBDIA,0,SYS,<image> <version>` and
   `$RBDIA,0,SYS,serial <serial>, reset reason <n>` (`rs_usb_log_start()`,
   `../rb-remote-sensor/components/rs_platform/src/rs_usb.c`). `rbcmdObserve` parses both per port
   into the identity table `{model, image, version, serial, seen}`. The model is the catalogue's
   `models[].match` regular expression tested on the image. The table is kept in memory only. A
   daemon restart misses the boot lines, so the identity falls back to the next source.
   **Firmware request** (RB-11, then rb-esp): a class G command `ID` that repeats the two lines,
   so RB-01 can ask instead of waiting for a power cycle.
2. **Set by the user.** `globalSettings.RBCMD_Devices map[string]string`: device path → model id.
   It is one map for all the port types, not a field on each entry. It is used when nothing was
   learned. A learned model that differs is shown next to it, and the learned one wins.
3. **Unknown.** Every catalogue command of the port's protocols is offered, plus the custom field.

Wiring: `handleAttitudeSerialLine(line, now)` becomes `handleAttitudeSerialLine(port, line, now)`.
It has two callers: `serialInputReader` passes `conn.DeviceString`, and `attitudeSerialReader`
passes `attitudeSerialDevice`. The tests change with it. `flarmSerialReader` calls
`rbcmdObserve(device, msg)` only while a command to that port is waiting for an answer, so the
traffic path costs nothing otherwise.

## 4. The catalogue: data, not code

`main/rbcmd_catalogue.json` is embedded with `go:embed` and served unchanged at
`GET /rbcmd/catalogue`. It is the one source for the UI forms, the value checks and the gate
class.

```json
{
  "version": 1,
  "source": "rb-esp docs/tech-debt/rbcmd-display-settings.md; rb-remote-sensor docs/protocol.md, 2026-12-23",
  "models": [
    {"id": "RB-11", "match": "^RB-?11", "protocol": "RBCMD", "ack": "rbdia-echo"},
    {"id": "RB-02", "match": "^RB-?02", "protocol": "RBCMD", "ack": "none"},
    {"id": "FLARM", "match": "", "protocol": "NMEA", "ack": "nmea-reply", "reply": "^\\$PFLAC,A,"}
  ],
  "commands": [
    {"name": "LIGHT", "models": ["RB-02"], "class": "A",
     "params": [{"name": "percent", "type": "int", "min": 0, "max": 100}],
     "help": "Backlight; 0 is dark"},
    {"name": "ATTRATE", "models": ["RB-11"], "class": "E", "flight": true,
     "params": [{"name": "hz", "type": "int", "min": 2, "max": 100}],
     "help": "$RBATT rate; not stored, 10 Hz at power-on"},
    {"name": "MAGCAL", "fixed": ["RESET"], "models": ["RB-02", "RB-11"], "class": "C",
     "help": "Deletes the compass calibration"},
    {"name": "MAGCAL", "fixed": ["START"], "models": ["RB-11"], "class": "D", "flight": true,
     "help": "In-flight compass calibration: needs a fix, samples above 55 km/h"},
    {"name": "CALIBRATION", "models": ["RB-11"], "class": "G",
     "answer": {"components": ["MAG", "AXIS"], "prefix": "CALIBRATION="}},
    {"name": "MAG", "fixed": ["CALIBRATION=*"], "models": ["RB-11"], "class": "C",
     "params": [{"name": "blob", "type": "text", "pattern": "^CALIBRATION=[-0-9.;]+$", "max": 70}]},
    {"name": "RESET", "fixed": ["ALL"], "models": ["RB-02", "RB-11"], "class": "F",
     "params": [{"name": "serial", "type": "serial"}]}
  ]
}
```

- **Entry key** = `name` + `fixed` (the first values, which are not editable). A lookup takes the
  longest `fixed` that matches, so `MAGCAL,RESET` is class C, `MAGCAL,START` class D and allowed
  in flight, and any other `MAGCAL` falls to a generic `MAGCAL` entry. A trailing `*` in a fixed
  value matches its prefix.
- **Param types:** `int {min,max}`, `number {min,max,decimals}`, `enum {values}`,
  `text {pattern,max}`, and `serial`. A `serial` param is pre-filled from the learned identity,
  and the pilot types it to confirm (§7.2 class F).
- **`flight`** overrides the class rule for one entry: `true` allows it in flight, `false` forbids it.
- **Load-time checks** (a Go test, plus a check at start that logs and disables the feature on
  failure): unique key per model, class A to G, `min ≤ max`, every `models` id exists, every name
  matches `^[A-Z][A-Z0-9]{0,11}$`, every regular expression compiles.

| To add | What changes |
|---|---|
| A firmware command | one JSON entry. No Go, no JS |
| A device model | one `models` entry |
| A parameter type | one validator in Go and one input in JS, each a `switch` case |
| A port type | one provider (§2.2) |
| A command for this aircraft only, with no build | a user preset (§5.3) |

**Toward one catalogue (§7.5).** This file can be the machine-readable table that the rb-esp and
RB-11 documents point to. `tools/rbcmd_catalogue_check.py` would list the names that
`../rb-remote-sensor/components/rs_core/src/rs_cmd.c` and the rb-esp document know but the JSON
does not. It is run by hand: CI cannot see the other repos.

## 5. Custom commands

### 5.1 What the free-text field takes

Each of these becomes the same line:

| Typed | Sent |
|---|---|
| `LIGHT,60` | `$RBCMD,LIGHT,60*hh` |
| `$RBCMD,LIGHT,60` | the same |
| `$RBCMD,LIGHT,60*00` (any checksum) | the same, checksum recomputed. The UI shows the line exactly as sent |
| `$PFLAC,R,ID`, to a target with `NMEA` | `$PFLAC,R,ID*hh`. Any talker and type: 1 to 6 capitals or digits after `$` |

### 5.2 Rules that nothing overrides (catalogue and custom alike)

- Printable ASCII only (0x20 to 0x7E). After the leading `$`, none of `$ * ! \ ^ ~`: the NMEA
  reserved characters, and the set RB-11 blanks in its echo.
- At most 82 characters, `*hh` and CR LF included.
- The command name matches `^[A-Z][A-Z0-9]{0,11}$`. Lower case is **refused** with the reason,
  not upper-cased: the device does not fold case, so RB-01 does not hide the mistake.
- One sentence per send.
- An `$RBCMD` to a port whose target has only `NMEA`, or the reverse, is refused.

### 5.3 How a custom line is classified

- The name and first values **match a catalogue entry** for the port's model: the values are
  checked as the form would check them. An invalid value is refused with the catalogue's reason.
  "Send unchecked" (`raw: true`) sends it anyway, gated as the stricter of that entry's class and
  CUSTOM. This covers firmware that is newer than the catalogue.
- **No match:** class **CUSTOM**. RB-01 cannot know what the line does, so CUSTOM is gated like
  class C: on the ground only, and confirmed (§6.3).
- **Presets.** `globalSettings.RBCMD_Presets []{Label, Model, Line}`. A line can be saved with a
  label, for a model or for all, and is shown as a button. Pressing it is the same as typing the
  line: same classification, same gate. This is how a user extends the list without a build.

## 6. The gate: who sends, and when

### 6.1 Origin

- **Kiosk:** the request comes from loopback (`127.0.0.1` or `::1`). The daemon serves HTTP
  itself (`http.ListenAndServe`, no proxy in front), so `r.RemoteAddr` is the real client. The
  kiosk loads `http://localhost/RB-01` (`image_build_rb/root/home/pi/display.sh`).
- **Network client** (Wi-Fi, Ethernet): refused unless `RBCMD_NetworkAllowed` (default
  `false`). Even then, the classes after A, B and G need a known GROUND (§6.3).
  `handleSettingsSetRequest` accepts this one setting only from loopback, so a Wi-Fi client
  cannot unlock itself.
- **Be honest about what this is.** `/setSettings` has no origin check today. A Wi-Fi client can
  already change `AttitudeSourcePriority` or the magnetometer offsets. The origin gate prevents
  accidents (an EFB app, a passenger's phone, a forgotten laptop). It is not a defence against
  an attacker on the aircraft Wi-Fi. That needs authentication on the whole API (outside this
  plan).

### 6.2 Flight state

`rbcmdFlightState()` returns GROUND, FLYING or UNKNOWN. A 1 Hz sampler in `rbcmd_gate.go` keeps
the last 10 s.

| State | Condition |
|---|---|
| FLYING | at any time in the last 10 s, either a fix (`GPSFixQuality > 0`) with `GPSGroundSpeed` ≥ 30 km/h (16.2 kt), or `IndicatedAirSpeed` ≥ 55 km/h (29.7 kt) from a pitot reading less than 2 s old (`PitotLastMeasurementTime`) |
| GROUND | for the whole 10 s, a fix with ground speed < 30 km/h, and either IAS < 55 km/h or no pitot |
| UNKNOWN | anything else: no fix in the hangar or on the bench |

- **UNKNOWN on the kiosk:** the confirm dialog asks "Is the aircraft on the ground?". If the pilot
  says yes, that one command is treated as GROUND and journaled as `ground confirmed by pilot`.
  Without this, the bench (never a fix indoors) could only send A, B and G. A network client
  cannot confirm.
- **FLYING:** no override.

Constants: `rbcmdGroundSpeedKmh = 30`, `rbcmdGroundIasKmh = 55`, `rbcmdStateWindow = 10 s`.

### 6.3 Class rules

The §7.2 proposal, as constants:

| Class | GROUND | UNKNOWN, kiosk confirms ground | FLYING | Network origin (when allowed) |
|---|---|---|---|---|
| A presentation, G read | yes | yes | yes | yes |
| B altimeter setting | yes | yes | yes, kiosk | yes |
| C data correction | yes | yes | **no** | GROUND only |
| D procedures | yes, but not the `flight: true` entries | as GROUND | only the `flight: true` entries | GROUND only |
| E link and rate | yes | yes | only `flight: true` (`ATTRATE`) | GROUND only |
| F destructive | yes, with the serial typed | yes, with the serial typed | **no** | **never** |
| CUSTOM | yes | yes | **no** | GROUND only |

Every class but A and G needs `confirmed: true` in the request. The UI sets it only after the
dialog has shown the target, the exact line, and the "worst case" text of the class
(rbcmd-commands.md §2). A request without it gets `409` with that text, so a script cannot skip
the dialog without seeing it.

## 7. Journal and answers

### 7.1 Journal

Every request, sent or refused, is one entry:
`{id, time, origin, target, model, class, line, result, reason, answers[]}`.

- **In memory:** a ring of 100 entries, at `GET /rbcmd/history`.
- **Daemon log:** `rbcmd: <target> <class> <line>: <result> [<reason>]`.
- **Flight log:** one row per sent command, written with `logAlert(AlertDataLogger{Event: "rbcmd", ...})`.
  The row does not go through the alert list. A calibration session of ten commands would
  otherwise push real alerts out of the 100 the list keeps (RB-HLR-ALR-220). A changed horizon
  can still be traced to the command that changed it.
- Refused requests go to the daemon log and the history only.

### 7.2 Answers

The catalogue `models[].ack` says how a model answers:

- **`rbdia-echo` (RB-11, today, with no firmware change).** `rs_node_receive()` says every
  command it **accepts** as `$RBDIA,0,SYS,<line>`. The text is cleaned by `rs_sentence.c`: `,`
  becomes `;`, `$ * ! \ ^ ~` and control characters become spaces, and the text is cut at 62
  characters.
  - RB-01 cleans the sent line the same way and waits 2 s for that text, as a prefix, from the
    same port. If it arrives, the result is `accepted`.
  - With no echo, the result is `no answer: dropped by the device (unknown, out of range, wrong
    serial) or not received`.
  - The echo is consumed by `rbcmdObserve` and is **not** passed to `applyRBDIA`. If it were,
    the SYS alert (one per component) would replace the boot or settings line it holds.
  - The other `$RBDIA` lines from that port in the next 5 s are attached to the entry. Examples
    are the `ATTRATE` chosen and why a `MAGCAL` was refused. `applyRBDIA` still lists them as
    usual.
- **`none` (RB-02 until rb-esp implements the command).** The result stays `sent`/`queued`. The UI
  names the indirect evidence: `$RBATT` field 16, the QNH in `$RBAIR`, and `$RBDSP` field 11.
- **`nmea-reply` (FLARM).** Lines matching `reply` on the same port within 2 s are attached
  (`$PFLAC,A,...`).
- **Blind port.** The result is `sent; this port is not read, no answer can be seen`.

**Read-back (G, `CALIBRATION`).** The `MAG` and `AXIS` `CALIBRATION=` lines are attached to the
entry and shown with **Restore**. Restore sends them back as `$RBCMD,MAG,CALIBRATION=...`: class
C, ground only, confirmed. Storing them per serial in RB-01 (§7.4) builds on this later.

**Contract to agree with the RB-11 session.** The echo is a side effect today. It becomes a
documented part of `../rb-remote-sensor/docs/protocol.md`: the text format, the cleaning, and
that only an accepted command is echoed. rb-esp is asked to echo the same way when it implements
`$RBCMD`, so RB-02 moves from `none` to `rbdia-echo`.

## 8. REST API

| Method and path | Body or query | Answer |
|---|---|---|
| `GET /rbcmd/targets` | none | `{flightState, origin, mayConfirmGround, targets: [{id, kind, label, protocols, open, readBack, model, modelSource: learned/set/unknown, serial, version}]}` |
| `GET /rbcmd/catalogue` | none | the embedded JSON, unchanged |
| `POST /rbcmd` | `{target, line}` or `{target, name, values[]}`, plus `confirmed`, `groundConfirmed`, `raw` | `200 {id, line, class, result, reason}`. `403` origin, `404` unknown target, `409` needs confirmation (with the text), `422` invalid (with the rule broken), `429` faster than 250 ms, `503` port closed |
| `GET /rbcmd/history` | `?since=<id>` | the entries after `id`, answers included |

The write is synchronous. The answer arrives later, and the page polls `/rbcmd/history` once a
second while it is open; a websocket is not needed at that rate. To document in
`docs/http-api.md`.

New settings, to document in `docs/settings-reference.md`:

| Setting | Default | Note |
|---|---|---|
| `RBCMD_Enabled` | `true` | off: `/rbcmd` answers 403 and the section is hidden |
| `RBCMD_NetworkAllowed` | `false` | changed from loopback only (§6.1) |
| `RBCMD_Devices` | `{}` | device path → model id (§3) |
| `RBCMD_Presets` | `[]` | `{Label, Model, Line}` (§5.3) |

## 9. User interface

A **Device commands** section in Settings (`web/plates/settings.html`, `js/settings.js`, help in
`settings-help.html`):

1. **Target:** every target, with its model and where that came from (learned, set or unknown),
   serial, version, and open/closed/blind. A model selector writes `RBCMD_Devices`.
2. **Commands** of the model. Those the gate does not allow now are greyed out, with the reason
   ("ground only", "kiosk only").
3. **Form** generated from `params`: number inputs with min and max, a select for an enum, the
   serial typed in for class F.
4. **Custom line:** a text field, **Send** and **Save as preset**, and the preset buttons.
5. **Confirm dialog:** the target, the exact line, the class and its worst case, and the
   "on the ground?" question when the state is UNKNOWN.
6. **History:** time, target, line, result, the answers attached.

The section works with the keypad: every RB-01 page has the knob (keypad-page-navigation). It
must also fit the panel sizes that open Settings on the kiosk.

## 10. Tests

**Go (`make check`):**

- Parse and normalise: the forms of §5.1; each refused character; exactly 82 characters passes
  and 83 fails; lower case; empty; two sentences; an `$RBCMD` to an `NMEA`-only target.
- The built line checks with `validateNMEAChecksum` and equals `appendNmeaChecksum`'s result.
- Catalogue: the embedded file loads and passes every load-time rule. Longest-`fixed` lookup.
  Each validator at min, max, min−1 and max+1, and on decimals.
- Gate: a table of class × state × origin × `groundConfirmed` × `flight`. UNKNOWN never passes C
  without the confirmation, and a network client cannot confirm.
- Flight state: sample sequences give GROUND, FLYING and UNKNOWN; the 10 s window; a stale pitot
  reading.
- Targets: an open and a closed serial output, a path in two entries, the merge order of providers.
- **One port:** a command to one serial output is in that queue only, in no other
  `clientConnections` entry and on no UDP/TCP client (pins rbcmd-commands.md §8). It is ahead
  of a full queue, and dropped after 2 s.
- **No relay:** an `$RBCMD` arriving on the UDP passthrough, BLE, FLARM-in or an `RB-SERIAL`
  input reaches no output (true today through the allow-lists; to pin).
- Echo: the cleaning, the 62-character cut, an echo from another port does not match, the 2 s
  timeout, and the echo does not reach `applyRBDIA`.
- Identity: the two boot SYS lines, the model match, learned against set.
- REST: loopback and non-loopback `RemoteAddr` (httptest); `RBCMD_NetworkAllowed` refused from a
  non-loopback `/setSettings`; the status codes of §8.

Each test carries `// Covers: RB-HLR-CMD-xxx` (§11).

**Integration (daemon-local-run):** `test/integration/test_rbcmd.py`. A pty pair (`socat`) is
configured as a serial output with `InputProtocol` 1. A stand-in node at the other end sends the
boot SYS lines and echoes commands the way `rs_node_receive` does. The test sends through REST
and checks the line on the wire, the history, and the flight log row.

**Display (rb01-display-tests):** the section renders from a fake catalogue, the form limits,
the confirm dialog, and a refused reason shown.

**Bench with a real RB-11:**
- `ATTRATE,5`: echoed, then `$RBDIA` names 5 Hz, and the `$RBATT` rate is measured.
- `CALIBRATION`: read back, restored, echoed.
- `MAGCAL,START` on the ground: refused by the node (no fix), and allowed by RB-01 only on
  FLYING.
- A custom `FOO,1`: CUSTOM class, and no echo.

## 11. Requirements and FHA

A new `requirements/RB-HLR-CMD.md`, draft:

| Id | Requirement |
|---|---|
| CMD-010 | A command is written to exactly one configured port, never to a network client |
| CMD-020 | RB-01 never relays an `$RBCMD` it receives on any input |
| CMD-030 | Every line sent meets §5.2 and carries a correct checksum |
| CMD-040 | Commands are allowed by class and flight state as in §6.3; an unknown state counts as flying unless the pilot confirms the ground on the kiosk |
| CMD-050 | A network client is refused unless the kiosk has allowed it, and then is limited as in §6.3 |
| CMD-060 | Every command sent is written to the flight log with its origin, target and line |
| CMD-070 | A line not in the catalogue is class CUSTOM: ground only, confirmed |
| CMD-080 | A device answer is reported only if it comes from the same port within its window |

**FHA** (`docs/certification/fha.md`), a candidate new failure condition: *a command changes a
stored correction, and the attitude, heading or altitude that every display uses is wrong, also
after a power cycle*. It is bounded by the gate (no C, E or F in flight), the device's own
checks, the confirmation, and the flight-log row that makes the cause traceable.

## 12. Phases

| # | Content | Done when |
|---|---|---|
| 1 | Core: parse and build, catalogue, targets, gate, journal, REST, no UI | `make check` green, the Go tests of §10 |
| 2 | UI section, presets | display test green, tried on the bench kiosk |
| 3 | Answers: echo matching, identity, `CALIBRATION` read-back and Restore | integration test, bench RB-11 |
| 4 | FLARM-in `NMEA` target, `$PFLAC` answers | bench T-Beam |
| later | `@serial` addressing (§7.3, needs firmware), calibration store per serial (§7.4), automatic commands (§7.1), GPS provider | owner decisions |

Cross-repo requests, sent by SendMessage once phase 1 starts:
- **RB-11:** make the echo a documented contract (§7.2), and add a class G `ID` command (§3).
- **rb-esp:** echo the same way, and take the catalogue JSON as the shared table (§4).

## 13. Defaults built in, for the owner to confirm or change

| # | Default | Where it changes |
|---|---|---|
| 1 | Ground = ground speed < 30 km/h and IAS < 55 km/h for 10 s (§7.2 proposal) | 3 constants, `rbcmd_gate.go` |
| 2 | UNKNOWN state: the pilot may confirm the ground on the kiosk, one command at a time | `rbcmdGate()` |
| 3 | Network clients off by default, and only the kiosk can turn them on | `RBCMD_NetworkAllowed` |
| 4 | CUSTOM is gated like class C: ground only, confirmed | the class table |
| 5 | A typed checksum is replaced, not checked | `rbcmdParse()` |
| 6 | Sent commands go to the flight log but not to the alert list | `rbcmd_journal.go` |
| 7 | No `@serial` until RB-11 and rb-esp parse it | catalogue `models[].addressing` |
| 8 | The learned identity is kept in memory only | the identity table |
