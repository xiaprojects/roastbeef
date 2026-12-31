# `$RBCMD` in RB-01: implementation plan

**Status:** plan, written 2026-12-23, corrected 2026-12-25 for RBP-008. Built 2026-12-27: RB-01 reads the hello
and shows it (`main/rbdsp.go`, `GET /devices`, Settings > AHRS). Built 2026-12-30: `InputProtocol` 2, RB-01's own hello,
the boot texts of an older RB-11. The rules of phase 2 too (`main/rbcmd.go`, `rbcmd_catalogue.go`, `rbcmd_gate.go`): what may go, and with which question. The ports, the history with the answers, the flight log row and
the HTTP addresses (`main/rbcmd_targets.go`, `rbcmd_journal.go`, `rbcmd_rest.go`). Built 2026-12-31: the page, `#/addons/devicecommands`. Not built: the presets, and "send unchecked" on the page. No real device tried.

The protocol, the hello `$RBDSP`, the handshake and the table of commands, devices and priorities
are in rb-platform, [docs/remote-commands.md](https://github.com/xiaprojects/rb-platform/blob/main/docs/remote-commands.md): the reference for every repository. The
requirement is RBP-008 there. This document is how RB-01 does its part. The command classes A to G
are in [rbcmd-commands.md](rbcmd-commands.md) §2.

## 0. What the owner decided (2026-12-23)

1. **Custom commands.** The user can send any command line, not only the ones RB-01 knows.
2. **Any configured device.** Every device mapped in the settings can be a target, not only
   the `RB-SERIAL` inputs.
3. **Easy to extend.** A new firmware command, device model or port type is added as data or
   one new file. The core does not change.

Decided on 2026-12-25:

4. **Replaced on 2026-12-31 by the speed check of RBP-009** (#433, RB-HLR-CMD-170 to -200). It was: **No limits for now**, so that it is easy to test in the hangar. A speed check comes later (RBP-009). RB-01 does not refuse a command because of speed, flight state or a missing GPS
   fix. The ground/flight gate of the first version of this plan is removed. The checks inside the
   devices stay.
5. **RB-02 confirms** a command as RB-11 does.
6. **The hello `$RBDSP`** tells the product, its software version, the protocol version and the
   command groups it obeys. RB-01 reads it, and sends its own.

Still open in rbcmd-commands.md: addressing (§7.3) and storing the calibration (§7.4). §13 lists the defaults this
plan uses.

## 1. Shape

```
 Settings page ──POST /rbcmd──► rbcmdSubmit(req)
                                  1 parse and normalise         rbcmdParse
                                  2 classify                    catalogue lookup, else CUSTOM
                                  3 check the values            catalogue params; custom: syntax only
                                  4 gate                        origin, confirmation
                                  5 build the line              checksum, CR LF
                                  6 write to ONE target         target registry
                                  7 journal                     daemon log, history, flight log
                                          │
                                          ▼
                                   target.write(line) ──wire──► device
                                                                  │
 port reader ── handleSerialLine(dev, line) ◄─────────────────────┘
                     └─► rbcmdObserve(dev, line): confirmation, $RBDIA answer, $RBDSP
```

| File | Content |
|---|---|
| `main/rbcmd.go` | parse, normalise, build, the `rbcmdSubmit()` pipeline |
| `main/rbcmd_catalogue.go` + `main/rbcmd_catalogue.json` (`go:embed`) | load, check and look up the catalogue; value validators |
| `main/rbcmd_targets.go` | the target registry and its three providers |
| `main/rbdsp.go` | the hello: parse, the identity table, RB-01's own hello (§3). No dependency on the commands: it is built first |
| `main/rbcmd_gate.go` | origin and confirmation rules |
| `main/rbcmd_journal.go` | history ring, answer matching |
| `main/rbcmd_rest.go` | `/rbcmd/*` |
| `main/rbcmd_*_test.go` | §10 |
| `web/RB-01/addons/devicecommands.html`, `.css`, `js/devicecommands.js` | the Device commands page |
| `requirements/RB-HLR-CMD.md` | the new requirements (§11) |

`rbcmdSubmit(req rbcmdRequest) rbcmdResult` is the one entry point. REST calls it today. A later
automatic sender (§7.1 "RB-01 by itself": `QNH` following the pilot's setting) calls the same
function with `Origin: "auto"`. The v1 allow-list for automatic commands is empty.

## 2. Targets: every configured device

### 2.1 Which settings entries are targets

| Settings entry | Write path | Protocols | Answers seen | v1 |
|---|---|---|---|---|
| `SerialOutputs[dev]`, any `Capability` | the open `clientConnections[dev]` queue, §2.3 | `RBCMD`, `NMEA` | with `InputProtocol` 1 (data and messages) or 2 (messages only, §2.4); otherwise blind | yes |
| `AttitudeSerialInDevice` and each `RemoteSensorDevices[]` | `remoteReader.write`, §2.3 | `RBCMD` | yes | yes |
| `FlarmSerialInDevice` | `flarmSerialPort.Write`, under a new `flarmSerialWriteMu` | `NMEA` (`$PFLAC`, ...), `RBCMD` | yes, the FLARM reader hands each line to `rbcmdObserve` | yes |
| `GpsManualDevice` | (`gps.go` owns it and writes the UBX configuration at start) | none | none | **no**: a stray line can undo the receiver's configuration. A later UBX/`$PUBX` provider |
| `Radio[]`, `Driver` SERIAL (KRT2) | (`radio_krt2.go`) | none | none | **no**: a binary protocol with its own writer |
| `Radio[]`, SDR | none | none | none | no: not a serial port |
| UDP, TCP and BLE clients | none | none | none | **never** (rbcmd-commands.md §3) |

All the v1 ports are opened read-write already: `tarm/serial` `OpenPort` uses `O_RDWR`. No new
open is needed.

- **A held port.** While [usb-firmware-update.md](usb-firmware-update.md) holds a port, a command to it is
  refused with "port held: firmware update".
- **One path in two entries.** `AttitudeSerialInDevice` can equal a `SerialOutputs` key. That is
  one target, written through the output queue. One writer per tty keeps each line whole.
- **A closed port.** A serial output with `Capability` 0 and no input is not opened
  (`serialInputNeeded`). It is listed with the state `closed`, and a command to it is refused
  with "port closed: give it an output or an input protocol". RB-01 does not open a port just
  for a command.
- **One wire, several listeners.** A serial output wired to two devices sends the command to
  both. The `@serial` address solves that (§7.3). Until then the target list shows the warning
  for every port on which hellos of two serial numbers arrive within 30 s.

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
    Hello     *rbdspHello // §3; nil = not available
    Model     string   // §3; "" = unknown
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
- **`AttitudeSerialInDevice`, `RemoteSensorDevices`, `FlarmSerialInDevice`.** One `Write` of the whole line
  under a write mutex of that port. Nothing else writes these ports today. The open ports of
  `attitudeSerialManager()` are in a map local to that function (`readers`): it moves to a package
  variable with its own mutex, and `remoteReader` gets `write(line)`. The result is `sent`, or
  `write failed: <err>`.
- **Pacing.** At most one command per target every 250 ms (`rbcmdMinInterval`). A faster one is
  refused, not queued. RB-11 holds one line of 80 characters at a time.

### 2.4 Reading a display without taking its data

An RB-09 prints back every line it receives (`Slave Data: …`, rb-esp `RB_Usb.c`). With
`InputProtocol` 1 on its port, RB-01 would take its own `$RBATT`, `$RBAIR` and `$RBEMS` for the data of a
node: the loopback of [slave-nmea-display-format.md](../integration/slave-nmea-display-format.md) §1. With
0 it cannot see the hello or the confirmation.

A new value, `SERIAL_INPUT_MESSAGES = 2`, reads **only** `$RBDSP` and `$RBDIA`. It is the setting for RB-04, RB-05
and RB-09. An older RB-01 takes 2 for "none" (`validSerialInputProtocol`), which is safe. The settings
page names the three values: "nothing", "sensor data and messages", "messages only (displays)".

## 3. Which device is on a port

RB-01 needs to know what the device obeys, for the commands it offers, and its serial number, for `RESET`
and `OFF`.

1. **The hello `$RBDSP`.** `parseRBDSP(fields)` in `main/rbdsp.go`, called from `handleSerialLine(dev, …)`, fills
   the identity table: device path → `{product, image, chip, version, serial, protocol, groups, seen}`.
   - Only field 1 must be valid. Any other field that is missing or unreadable is "unknown".
   - Field 15 or 16 missing or unreadable: the device obeys no command.
   - Product 1 is dropped: it is RB-01's own hello coming back.
   - Not available after 30 s without a valid hello (three periods). A replug or a daemon restart needs no
     special case: the next hello comes within 10 s.
   - It never marks a source healthy: `remoteSensor.mark()` and `lastLine` are not touched.
2. **The boot texts of an older RB-11.** `$RBDIA,0,SYS,<image> <version>` and `$RBDIA,0,SYS,serial <serial>, …`
   come once, at its start. They fill image, version and serial only when there is no hello.
3. **Set by the user.** `globalSettings.RBCMD_Devices map[string]string`: device path → model id. Used only
   without a hello. The hello wins, and a difference is shown.
4. **Unknown.** Only the free text line.

The first plan asked for a class G command `ID`. It is not needed: the hello repeats.

**RB-01's own hello.** `$RBDSP,1,,<stratuxVersion>,,,,,<uptime>,,,,,,,1,0,,*hh`, every 10 s, to each open serial output
with the NMEA capability. It goes into that output's queue, as a command does (§2.3) but with priority 4 like
`$RBATT`. **Not** through `sendNetFLARM()`: that also reaches the UDP, TCP and Bluetooth clients.

**Where it shows.** `GET /devices`, from memory (§8). **Not** in `RemoteSensorStatus`: that struct is a row of the flight log
once a second (`logRemoteSensor()`, `main/datalog.go`), a flight log can go to the cloud, and the hello has a
serial number.

[usb-firmware-update.md](usb-firmware-update.md) uses this table, not a second one.

## 4. The catalogue: data, not code

`main/rbcmd_catalogue.json` is embedded with `go:embed` and served unchanged at
`GET /rbcmd/catalogue`. It is the one source for the UI forms, the value checks and the gate
class.

```json
{
  "version": 1,
  "source": "rb-platform docs/remote-commands.md, 2026-12-25",
  "groups": {"DISPLAY": 1, "ATTITUDE": 16, "COMPASS": 32, "LINK": 512, "CALDATA": 2048, "ENGINE": 4096, "GAUGES": 16384, "SYSTEM": 8192},
  "models": [
    {"id": "RB-11 sensor", "product": 11, "groups": "2BF0", "protocol": "RBCMD", "ack": "rbdia"},
    {"id": "RB-11 engine", "product": 11, "groups": "3000", "protocol": "RBCMD", "ack": "rbdia"},
    {"id": "RB-02", "product": 2, "groups": "0", "protocol": "RBCMD", "ack": "rbdia"},
    {"id": "FLARM", "protocol": "NMEA", "ack": "nmea-reply", "reply": "^\\$PFLAC,A,"}
  ],
  "commands": [
    {"name": "LIGHT", "group": "DISPLAY", "since": {"2": 1, "4": 1, "5": 1, "7": 1, "9": 1}, "class": "A",
     "params": [{"name": "percent", "type": "int", "min": 0, "max": 100}],
     "help": "Backlight; 0 is dark"},
    {"name": "EMSBAR", "group": "ENGINE", "since": {"4": 1}, "class": "C",
     "params": [{"name": "kind", "type": "enum", "values": ["CHT", "EGT"]},
                {"name": "bottom", "type": "int", "min": 0, "max": 1000}, {"name": "top", "type": "int", "min": 0, "max": 1000},
                {"name": "green", "type": "int", "min": 0, "max": 1000}, {"name": "yellow", "type": "int", "min": 0, "max": 1000},
                {"name": "red", "type": "int", "min": 0, "max": 1000}],
     "help": "Scale and colours of the RB-04 engine bars, degrees C"},
    {"name": "ATTRATE", "group": "LINK", "since": {"11": 1}, "class": "E",
     "params": [{"name": "hz", "type": "int", "min": 2, "max": 100}],
     "help": "$RBATT rate; not stored, 10 Hz at power-on"},
    {"name": "MAGCAL", "fixed": ["RESET"], "group": "COMPASS", "since": {"2": 2, "7": 2, "11": 1}, "class": "C",
     "help": "Deletes the compass calibration"},
    {"name": "MAGCAL", "fixed": ["START"], "group": "COMPASS", "since": {"2": 1, "7": 1, "11": 1}, "class": "D",
     "help": "In-flight compass calibration: needs a fix, samples above 55 km/h"},
    {"name": "CALIBRATION", "group": "CALDATA", "since": {"11": 1}, "class": "G",
     "answer": {"components": ["MAG", "AXIS"], "prefix": "CALIBRATION="}},
    {"name": "MAG", "fixed": ["CALIBRATION=*"], "group": "CALDATA", "since": {"11": 1}, "class": "C",
     "params": [{"name": "blob", "type": "text", "pattern": "^CALIBRATION=[-0-9.;]+$", "max": 70}]},
    {"name": "RESET", "fixed": ["ALL"], "group": "SYSTEM",
     "since": {"2": 2, "4": 2, "5": 2, "7": 2, "9": 2, "11": 1}, "class": "F",
     "params": [{"name": "serial", "type": "serial"}]}
  ]
}
```

- **Offered** when the hello has a product listed in `since`, the group bit in field 16, and a field 15 at least the
  number in `since`. That number is the priority P1 to P3 of the RB-02 family. Without a hello, the model set by
  the user gives the product and the groups, at version 1. An RB-02 without fields 15 and 16 obeys nothing: `"0"`.
- **Entry key** = `name` + `fixed` (the first values, which are not editable). A lookup takes the
  longest `fixed` that matches, so `MAGCAL,RESET` is class C, `MAGCAL,START` class D,
  and any other `MAGCAL` falls to a generic `MAGCAL` entry. A trailing `*` in a fixed
  value matches its prefix.
- **Param types:** `int {min,max}`, `number {min,max,decimals}`, `enum {values}`,
  `text {pattern,max}`, and `serial`. A `serial` param is pre-filled from the hello,
  and the pilot types it to confirm (§7.2 class F).
- **Load-time checks** (a Go test, plus a check at start that logs and disables the feature on
  failure): unique key per product, class A to G, a known group, `min ≤ max`, every name
  matches `^[A-Z][A-Z0-9]{0,11}$`, every regular expression compiles.

| To add | What changes |
|---|---|
| A firmware command | one JSON entry. No Go, no JS |
| A device model | one `models` entry |
| A parameter type | one validator in Go and one input in JS, each a `switch` case |
| A port type | one provider (§2.2) |
| A command for this aircraft only, with no build | a user preset (§5.3) |

**One table (§7.5).** The table for people is rb-platform `docs/remote-commands.md`. This file is the same table for
the program. `tools/rbcmd_catalogue_check.py` compares the two, and with `rs_cmd.c` of RB-11. A copy in
`main/testdata/` lets CI run it here, as rb-platform `docs/parallel-work.md` rule 8 asks for a copied file.

**As built, 2026-12-30**, where it differs: no fixed value ends in `*` (`MAG` and `AXIS` check their whole text by pattern); there is no `answer`, `protocol`
or `ack` (RB-01 shows what the device says, and FLARM is phase 5); an entry can have its own `warning`; `check` names the limits between its values. A device that needs
other values has its own entry: `PANEL` takes whole degrees on RB-11 and decimals on RB-02. The comparison with the table is a Go test,
`TestRbcmdCatalogueIsTheTable`, and no tool in `tools/`. When the table changes, copy it to `main/testdata/remote-commands.md`: the test then says what is missing.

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
  reserved characters, and the set RB-11 blanks in its confirmation.
- At most 82 characters, `*hh` and CR LF included.
- The command name matches `^[A-Z][A-Z0-9]{0,11}$`. Lower case is **refused** with the reason,
  not upper-cased: the device does not fold case, so RB-01 does not hide the mistake.
- One sentence per send.
- An `$RBCMD` to a port whose target has only `NMEA`, or the reverse, is refused.

### 5.3 How a custom line is classified

- The name and first values **match a catalogue entry** for the port's model: the values are
  checked as the form would check them. An invalid value is refused with the catalogue's reason.
  "Send unchecked" (`raw: true`) sends it anyway, confirmed as CUSTOM. This covers firmware that is newer than the catalogue.
- **No match:** class **CUSTOM**. RB-01 cannot know what the line does, so CUSTOM is
  always confirmed (§6.2).
- **Presets.** `globalSettings.RBCMD_Presets []{Label, Model, Line}`. A line can be saved with a
  label, for a model or for all, and is shown as a button. Pressing it is the same as typing the
  line: same classification, same gate. This is how a user extends the list without a build.

## 6. The gate: who sends, and with what confirmation

### 6.1 Origin

- **Kiosk:** the request comes from loopback (`127.0.0.1` or `::1`). The daemon serves HTTP
  itself (`http.ListenAndServe`, no proxy in front), so `r.RemoteAddr` is the real client. The
  kiosk loads `http://localhost/RB-01` (`image_build_rb/root/home/pi/display.sh`).
- **Network client** (Wi-Fi, Ethernet): refused unless `RBCMD_NetworkAllowed` (default
  `false`). `RESET` and `OFF` (class F) never come from the network.
  `handleSettingsSetRequest` accepts this one setting only from loopback, so a Wi-Fi client
  cannot unlock itself.
- **Be honest about what this is.** `/setSettings` has no origin check today. A Wi-Fi client can
  already change `AttitudeSourcePriority` or the magnetometer offsets. The origin gate prevents
  accidents (an EFB app, a passenger's phone, a forgotten laptop). It is not a defence against
  an attacker on the aircraft Wi-Fi. That needs authentication on the whole API (outside this
  plan).

### 6.2 Confirmation

| Class | Screen of RB-01 | Network, when allowed |
|---|---|---|
| A presentation, G read | sent at once | sent at once |
| B altimeter setting, C data correction, D procedures, E link and rate, CUSTOM | confirmed | confirmed |
| F destructive | confirmed, with the serial number typed | never |

- `confirmed: true` in the request says that the pilot confirmed. The UI sets it only after the dialog has shown the
  target, the exact line, and the "worst case" text of the class (rbcmd-commands.md §2). A request without it
  gets `409` with that text, so a script cannot skip the dialog without seeing it.
- `CLOCK`, `ARC` and `GYROADJ` are confirmed although they are class A: `"confirm": true` in their entry.
- `ARC`, `EMSBAR` and `EMSNUM` (RB-04 engine numbers, prepared: no device announces its group yet) have limits between their values (rb-platform `docs/remote-commands.md`): one validator in Go for each. They
  are never sent unchecked: `raw` is refused, because rb-esp can fail at every start with a bad dial, and a wrong order of colours hides a hot engine.

### 6.3 No limit by flight state for now (owner, 2026-12-25)

**Replaced on 2026-12-31:** while the aircraft moves, `rbcmdGate()` refuses the classes C, D, E and F and free lines, but `ATTRATE`,
`MAGALIGN` and `MAGCAL` with `START`, `ACCEPT` or `CANCEL` (RBP-009, #433). The text below is the state before.

The reason is testing in the hangar. **The place for the later check** (RBP-009) is one function, `rbcmdGate()`: it gets the request
and the class, and will also ask `notOnGround()` (`main/ahrstrim.go`), which accepts a hangar without GPS. Nothing else
should decide whether a command may go.

RB-01 does not look at ground speed, airspeed or the GPS fix before it sends. The first version of this plan refused
classes C, E and F in flight, and treated an unknown state as flight.

What follows from it, for the FHA (§11): a stored correction can be changed in flight, and then the attitude or the heading
used by every display is wrong until it is corrected. The confirmation, the checks inside the device and the flight log
row remain. The device's checks are not RB-01's to remove: `MAGCAL,START` still needs a GPS fix, `IASZERO` still refuses a
pressure over 150 Pa.

The firmware update over USB is another function and keeps its own ground check
([usb-firmware-update.md](usb-firmware-update.md) §6).

## 7. Journal and answers

### 7.1 Journal

Every request, sent or refused, is one entry:
`{id, time, origin, target, model, class, line, result, reason, answers[]}`.

- **In memory:** a ring of 100 entries, at `GET /rbcmd/history`.
- **Daemon log:** `rbcmd: <target> <class> <line>: <result> [<reason>]`.
- **Flight log:** a serial number in the line is cut to its last 4 characters (`RESET,ALL,…1E20`). One row per sent command, written with `logAlert(AlertDataLogger{Event: "rbcmd", ...})`.
  The row does not go through the alert list. A calibration session of ten commands would
  otherwise push real alerts out of the 100 the list keeps (RB-HLR-ALR-220). A changed horizon
  can still be traced to the command that changed it.
- Refused requests go to the daemon log and the history only.

### 7.2 Answers

The catalogue `models[].ack` says how a model answers:

- **`rbdia` (RB-11, and the RB-02 family from protocol version 1).** The device says every command it
  understands and carries out as `$RBDIA,0,SYS,<line>`. The text is cleaned: `,`
  becomes `;`, `$ * ! \ ^ ~` and control characters become spaces, and the text is cut at 62
  characters.
  - RB-01 cleans the sent line the same way and waits 2 s for that text, as a prefix, from the
    same port. If it arrives, the result is `confirmed`: **understood, not succeeded**.
  - With no confirmation, the result is `no answer: dropped by the device (unknown, out of range, wrong
    serial) or not received`. RB-01 does not send it again by itself: an action would run twice.
  - The confirmation is consumed by `rbcmdObserve` and is **not** passed to `applyRBDIA`. If it were,
    the SYS alert (one per component) would replace the boot or settings line it holds.
  - A `$RBCMD` line that comes back is not a confirmation: an RB-09 prints back whatever it receives.
  - The other `$RBDIA` lines from that port in the next 5 s are attached to the entry. Examples
    are the `ATTRATE` chosen and why a `MAGCAL` was refused. `applyRBDIA` still lists them as
    usual.
  - **Today's RB-11** confirms in the sensor node only, and there also `TCCAL`, which it does not carry out. The engine node
    says nothing. RBP-008-28 corrects both; until then "no answer" from an engine node is not a failure.
- **`nmea-reply` (FLARM).** Lines matching `reply` on the same port within 2 s are attached
  (`$PFLAC,A,...`).
- **Blind port.** The result is `sent; this port is not read, no answer can be seen`.

**Read-back (G, `CALIBRATION`).** The `MAG` and `AXIS` `CALIBRATION=` lines are attached to the
entry and shown with **Restore**. Restore sends them back as `$RBCMD,MAG,CALIBRATION=...`: class
C, confirmed. Storing them per serial in RB-01 (§7.4) builds on this later.

**The contract** is in rb-platform `docs/remote-commands.md` (Handshake).

## 8. REST API

| Method and path | Body or query | Answer |
|---|---|---|
| `GET /devices` | none | `[{device, product, version, serial, features, protocol, groups, chip, image, ageMs, available, source: hello/boot/none}]` |
| `GET /rbcmd/targets` | none | `[{id, label, open, held, readBack, model, offer[]}]`. The identity is in `/devices`, with the same path. Frozen in rb-platform `docs/rbp-008/interfaces.md` |
| `GET /rbcmd/catalogue` | none | the embedded JSON, unchanged |
| `POST /rbcmd` | `{target, line}` or `{target, name, values[]}`, plus `confirmed`, `raw` | `200 {id, line, class, result, reason}`. `403` origin, `404` unknown target, `409` needs confirmation (with the text), `422` invalid (with the rule broken), `429` faster than 250 ms, `503` port closed or held |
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

A page of its own in the RB-01 interface, `web/RB-01/addons/devicecommands.html` with its `.css` and `js/`, opened from the
settings page (`web/RB-01/addons/settings.html`). The old interface in `web/plates/` does not get it:

1. **Target:** every target, with its product and software version from the hello, or "not available",
   serial, and open/closed/blind. A model selector writes `RBCMD_Devices`.
2. **Commands** the device obeys, by group. Those it lacks are not shown. From the network, those not
   allowed are greyed out with the reason ("only on the RB-01 screen").
3. **Form** generated from `params`: number inputs with min and max, a select for an enum, the
   serial typed in for class F.
4. **Custom line:** a text field, **Send** and **Save as preset**, and the preset buttons.
5. **Confirm dialog:** the target, the exact line, the class and its worst case.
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
- Gate: a table of class × origin × `confirmed`. Class F from the network is always refused.
- No limit: the same request gives the same result on the ground, at 100 kt and without a fix.
- Hello: the 14 fields of rb-esp 1.7.4, 16 fields, the RB-11 form, log text in front, product 1, 29 s and 31 s of
  silence, fields 15 and 16 missing, empty, `x`, negative. A hello alone makes no source healthy.
- `InputProtocol` 2: `$RBATT`, `$RBAIR`, `$RBEMS`, `$RBCYL` and `$RBCMD` printed back change nothing.
- Own hello: in the queue of each serial output, on no UDP, TCP or Bluetooth client.
- Offer: product, group and version each missing in turn.
- Targets: an open and a closed serial output, a path in two entries, the merge order of providers.
- **One port:** a command to one serial output is in that queue only, in no other
  `clientConnections` entry and on no UDP/TCP client (pins rbcmd-commands.md §8). It is ahead
  of a full queue, and dropped after 2 s.
- **No relay:** an `$RBCMD` arriving on the UDP passthrough, BLE, FLARM-in or an `RB-SERIAL`
  input reaches no output (true today through the allow-lists; to pin).
- Confirmation: the cleaning, the 62-character cut, one from another port does not match, the 2 s
  timeout, a returned `$RBCMD` does not count, and it does not reach `applyRBDIA`.
- Identity: the hello wins over the two boot SYS lines, and those over the model set.
- REST: loopback and non-loopback `RemoteAddr` (httptest); `RBCMD_NetworkAllowed` refused from a
  non-loopback `/setSettings`; the status codes of §8.

Each test carries `// Covers: RB-HLR-CMD-xxx` (§11).

**Integration (daemon-local-run):** `test/integration/test_rbcmd.py`. A pty pair (`socat`) is
configured as a serial output with `InputProtocol` 1. A stand-in node at the other end sends the
hello and confirms commands the way `rs_node_receive` does. The test sends through REST
and checks the line on the wire, the history, and the flight log row.

**Display (rb01-display-tests):** the section renders from a fake catalogue, the form limits,
the confirm dialog, and a refused reason shown.

**Bench with a real RB-11:**
- `ATTRATE,5`: confirmed, then `$RBDIA` names 5 Hz, and the `$RBATT` rate is measured.
- `CALIBRATION`: read back, restored, confirmed.
- `MAGCAL,START` on the ground: sent by RB-01, refused by the node (no fix), the reason shown.
- The hello: product, version and groups shown; the cable out for 30 s gives "not available".
- A custom `FOO,1`: CUSTOM class, and "no answer".

## 11. Requirements and FHA

A new `requirements/RB-HLR-CMD.md`, draft:

| Id | Requirement |
|---|---|
| CMD-010 | A command is written to exactly one configured port, never to a network client |
| CMD-020 | RB-01 never relays an `$RBCMD` it receives on any input |
| CMD-030 | Every line sent meets §5.2 and carries a correct checksum |
| CMD-040 | A command is sent only with the confirmation of §6.2. The speed check: CMD-170 to -200 |
| CMD-050 | A network client is refused unless the kiosk has allowed it, and then is limited as in §6.2 |
| CMD-060 | Every command sent is written to the flight log with its origin, target and line |
| CMD-070 | A line not in the catalogue is class CUSTOM: always confirmed |
| CMD-080 | A device answer is reported only if it comes from the same port within its window |
| CMD-090 | The identity of a device comes from its hello, and is not available after 30 s without one |
| CMD-100 | RB-01 sends its own hello on serial outputs only |
| CMD-110 | An input set to "messages only" never gives attitude, air or engine data |
| CMD-120 | A command is offered only if the device's product, groups and protocol version include it |

**FHA** (`docs/certification/fha.md`), a candidate new failure condition: *a command changes a
stored correction, and the attitude, heading or altitude that every display uses is wrong, also
after a power cycle*. It can happen **in flight**, because RB-01 has no limit there (§6.3). It
is bounded by the confirmation, the device's own checks, and the flight-log row that makes the cause traceable.

## 12. Phases

| # | Content | Done when |
|---|---|---|
| 1 | The hello: `rbdsp.go`, `InputProtocol` 2, own hello, status, shown in Settings | `make check` green; the versions of a bench RB-02 and RB-11 shown |
| 2 | Sender without a screen: parse and build, catalogue, targets, gate, journal, REST | the Go tests of §10 |
| 3 | UI section, presets | display test green, tried on the bench kiosk |
| 4 | Confirmation, commands by device, `CALIBRATION` read-back and Restore | integration test, bench RB-11 |
| 5 | FLARM-in `NMEA` target, `$PFLAC` answers | bench T-Beam |
| later | `@serial` addressing (§7.3, needs firmware), calibration store per serial (§7.4), automatic commands (§7.1), GPS provider | owner decisions |

The work is split into packages for several builders, with frozen interfaces, in rb-platform `docs/rbp-008/`: phase 1 is
WP5 and WP6, phase 2 WP7 and WP8, phases 3 and 4 WP9. An RB-11 is enough to test phases 2 to 4, and the fake device of WP10
needs no hardware at all.

## 13. Defaults built in, for the owner to confirm or change

| # | Default | Where it changes |
|---|---|---|
| 1 | Network clients off by default, and only the kiosk can turn them on | `RBCMD_NetworkAllowed` |
| 2 | CUSTOM is always confirmed | the class table |
| 3 | A typed checksum is replaced, not checked | `rbcmdParse()` |
| 4 | Sent commands go to the flight log but not to the alert list | `rbcmd_journal.go` |
| 5 | No `@serial` until RB-11 and rb-esp parse it | catalogue `models[].addressing` |
| 6 | The identity is kept in memory only | the identity table |
