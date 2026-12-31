# Software High-Level Requirements — Connected displays (`DSP`)

Function: know which browser displays are connected, and send a key or a page to one of them.

Design and owner decisions: [`../docs/tech-debt/connected-displays.md`](../docs/tech-debt/connected-displays.md).
Rules and field definitions:
[`../docs/certification/standards/requirements.md`](../docs/certification/standards/requirements.md).

Built 2026-12-28. The port of a knob, its keys, and the list for an RB-12 (120 to 170) built 2026-12-30. Not tried on a unit, nor with a real knob.

### RB-HLR-DSP-010 — Every connected display is listed

**The system shall list at `GET /display`, by identifier, the name, size, sound state, page and open
panels of each display from its last heartbeat, with the address it came from and its age.**

- **Parent:** none
- **Source:** `main/displays.go` `displayHeard()`, `connectedDisplays()`
- **Verification:** test
- **Derived:** yes

Derived. The identifier, not the name, is the key: two displays with the same name, or with none, are
two entries.

### RB-HLR-DSP-020 — A silent display leaves the list

**The system shall not list a display whose last heartbeat is more than 60 s old.**

- **Parent:** none
- **Source:** `main/displays.go` `displaysForget()`
- **Verification:** test
- **Derived:** yes

Derived. The age is on the monotonic clock: the wall clock jumps at the first GPS fix.

### RB-HLR-DSP-030 — A bad heartbeat has no effect on the keys

**The system shall ignore a message from a display that is not a valid heartbeat or is longer than
4096 bytes, keep its socket open, and list at most 32 displays, dropping the oldest.**

- **Parent:** none
- **Source:** `main/displays.go` `readDisplaySocket()`, `displayHeard()`
- **Verification:** test
- **Derived:** yes

Derived. The socket is the one that carries the keys and the voice commands, and any client on the
Wi-Fi can write to it.

### RB-HLR-DSP-040 — A command for one display acts on that display only

**A display shall ignore a key, page or voice event whose `targetId` is not its own identifier.**

- **Parent:** none
- **Source:** `main/keypad.go` `KeyEvent`; `web/RB-01/services/servicedisplay.js` `displayIsTarget()`
- **Verification:** test
- **Derived:** yes

### RB-HLR-DSP-050 — A display sends a heartbeat

**Each display shall send a heartbeat every 10 s ± 1.5 s while its socket is open, and within 2 s of a
change of its name, size, sound state, page or open panels.**

- **Parent:** none
- **Source:** `web/RB-01/services/servicedisplay.js` `DisplayService()`
- **Verification:** test
- **Derived:** yes

A browser slows the timers of a hidden tab: such a display can leave the list.

### RB-HLR-DSP-060 — The pilot names the display in Settings

**The settings page shall store the display name typed by the pilot, up to 32 characters and without
outer spaces, in that display only, and remove it when the field is empty.**

- **Parent:** none
- **Source:** `web/RB-01/addons/js/settings.js` `displaySection`
- **Verification:** test
- **Derived:** yes

### RB-HLR-DSP-070 — A named display ignores commands for another name

**A display that has a name shall ignore a key or page command whose `target` is a different name, letter
case and outer spaces apart; a display without a name shall obey every `target`.**

- **Parent:** none
- **Source:** `web/RB-01/services/servicedisplay.js` `displayIsTarget()`
- **Verification:** test
- **Derived:** yes

### RB-HLR-DSP-080 — The remote control cannot press itself

**A display showing the displays addon shall ignore the knob keys sent by a displays addon.**

- **Parent:** none
- **Source:** `web/RB-01/services/servicekeypad.js`
- **Verification:** test
- **Derived:** yes

Derived. Otherwise PUSH sent to a display on that page presses its own PUSH, without end.

### RB-HLR-DSP-120 — A key of a knob works the default displays

**On a `$RBCMD,NAV` with an empty display name from a serial input, the system shall send the key within 200 ms to each display
that says it is the default and was heard in the last 25 s, and to no other, without holding up the reader of the port.**

- **Parent:** none
- **Source:** `main/displaycmd.go` `handleDisplayCommand()`, `commandDisplays()`; `main/uibroadcast.go` `TrySendJSON()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-015-20). The keys are those of the USB knob, and the keypad mapping of the pages gives them their meaning.
Attitude can come on the same port: when the displays do not take their messages, the press is dropped and not kept.

### RB-HLR-DSP-122 — The pilot sets the default display

**The settings page of each display shall let the pilot say that it is the default, off until then, keep it in that display only,
and name the other default displays.**

- **Parent:** none
- **Source:** `web/RB-01/addons/js/settings.js` `displaySection`; `web/RB-01/services/servicedisplay.js` `displayDefaultGet()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-015-22). A page that does not send the field is not the default.

### RB-HLR-DSP-125 — A key that is not good is dropped

**The system shall drop, with no effect, a `NAV` or `SHOW` with a wrong checksum, an unknown key, or a field missing or one too
many; one in the first second after its port was opened; the lines of a port beyond 40 in a second; and every one that does not
come from a serial input.**

- **Parent:** none
- **Source:** `main/displaycmd.go` `displayCommandKey()`, `noteSerialOpened()`; `main/remotesensor.go` `handleSerialMessage()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-015-24). A sender can have old presses in its buffer when the port is opened.

### RB-HLR-DSP-130 — A knob is read as long as it is plugged in

**The system shall open each serial device of `ControlSerialDevices`, keep it open while it sends nothing, and open it again
within 5 s after it was pulled and plugged in.**

- **Parent:** none
- **Source:** `main/controlport.go` `openControlPort()`, `controlSerialStep()`; `web/RB-01/addons/js/settings.js` `knobState()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-015-26). A knob is silent until it is turned. The reader of a sensor ends after 2.5 s of silence, and a press
in the seconds after that would be lost.

### RB-HLR-DSP-135 — A knob is no sensor and no GPS

**The system shall take only the messages `$RBCMD`, `$RBDSP` and `$RBDIA` from the port of a knob, shall not use it as a source of
attitude, air, engine or position data, shall not raise an alert for its silence, and shall not open it in the GPS search.**

- **Parent:** none
- **Source:** `main/controlport.go` `handleControlLine()`, `gpsPortIsControl()`, `gpsMayOpen()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-015-26). udev gives every ESP32 on USB the name `/dev/serialin`, which the GPS search opens when it finds no
better one.

### RB-HLR-DSP-140 — A port has one reader

**The system shall not open the port of a knob, by any of its names, while the settings give that port to a remote sensor,
the FLARM input, the GPS or a serial output, or while another function has it open, and shall say in the settings which one.**

- **Parent:** none
- **Source:** `main/controlport.go` `controlPortTaken()`, `controlReadDevices()`, `controlSerialStep()`
- **Verification:** test
- **Derived:** yes

Derived. Two readers of one port take each other's bytes: a GPS set as a knob by mistake must stay the GPS.

### RB-HLR-DSP-150 — A screen is opened by its code

**On a `$RBCMD,SHOW` from a serial input, the system shall send the word of the keypad mapping for that screen to the displays the
command is for, and shall drop a code that is not in the interfaces.**

- **Parent:** none
- **Source:** `main/displaystatus.go` `displayScreens`, `screenWord()`; `main/displaycmd.go` `displayCommandKey()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-015-50). The pilot can give a word another page: then `SHOW` opens that one. RB-HLR-DSP-125 holds for `SHOW` too.

### RB-HLR-DSP-160 — An RB-12 is told which displays there are

**The system shall send the list of the displays as `$RBSTA,DSP`, at most 8, every 2 s and within 500 ms of a change, to the port of a device
with a hello of product line 12 in the last 30 s, and to no other port or network client. A port that does not take its lines shall hold up nothing.**

- **Parent:** none
- **Source:** `main/displaystatus.go` `displayStatusStep()`, `displayStatusLines()`; `main/controlport.go` `controlWrite()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-015-60). The port must be in the list "Knobs and RB-12". With more than 8 displays those without a name are left out first: an
RB-12 cannot choose them. A change within 500 ms is from the heartbeat; the display sends that within about 1 s.

### RB-HLR-DSP-165 — A silent display is not in the list

**The system shall not list, nor send a command to, a display that has been silent for 25 s.**

- **Parent:** none
- **Source:** `main/displaycmd.go` `liveDisplays()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-015-62).

### RB-HLR-DSP-170 — A command with a name is for that name only

**The system shall do a `NAV` or `SHOW` with a display name on every display with that name, and on no other: with no such display, on none.**

- **Parent:** none
- **Source:** `main/displaycmd.go` `commandDisplays()`; `main/displaystatus.go` `wireName()`
- **Verification:** test
- **Derived:** yes

Derived (RBP-015-64). Names are compared as they go on the wire (any character but letters, digits, space, `.`, `-` and `_` is one `_`), without
capitals.

### RB-HLR-DSP-180 — The keys change page without a list of pages

**When `navigation.json` is empty, cannot be read or has no list of pages, the display shall use its built-in list for the keys and swipes
that change page, and the settings page shall say so and offer that list to save.**

- **Parent:** none
- **Source:** `web/RB-01/services/servicekeypad.js` `KEYPAD_NAVIGATION_DEFAULT`; `web/RB-01/addons/js/settings.js` `loadEmpty()`; issue #241
- **Verification:** test
- **Derived:** yes

Derived: a unit that lost power during a save had an empty file, and its page controls did nothing. A list that the pilot saved empty on
purpose stays empty.

### RB-HLR-DSP-200 — A VOR course pointer only for a radial that can be used

**The VOR page shall draw the course pointer in VOR mode only while the receiver reports the radial as usable (status 4 or 5) and its
own values have changed in the last 6 s, and shall show "NO DATA" when they have not.**

- **Parent:** none
- **Source:** `web/RB-01/addons/js/vor.js` `vorShown()`, `renderHSI()`; `web/RB-01/addons/vor.html`
- **Verification:** test
- **Derived:** yes

Derived (rb-vor interface v2.4, 3.3, 3.12, 4.1, 4.2). The receiver sends the last radial also with no signal, and one that was killed
leaves its last values on the bridge. A frame proves nothing: the daemon sends the whole map for a value of any sender.
The limit was 4 s until 2026-12-30: the receiver, measured on a steady synthetic signal, was silent for up to 4.0 s, so a healthy bearing could
blink. With 6 s the last bearing of a receiver that has stopped stays 2 s longer (maintainer, 2026-12-30).
For a receiver that sends a heartbeat RB-HLR-DSP-201 applies instead. Without one, the bar of a localizer and the marker of a glide slope whose
receiver was killed are not covered.

### RB-HLR-DSP-201 — Nothing from a VOR receiver that has stopped

**While a VOR, localizer or glide slope channel is selected on a receiver that sends a heartbeat, the VOR page shall show "NO DATA", and no
VOR course pointer, deviation bar, glide slope marker or measured value, when the heartbeat has not changed for 6 s.**

- **Parent:** none
- **Source:** `web/RB-01/addons/js/vor.js` `receiverStopped()`, `vorShown()`, `locShown()`, `gsShown()`, `reading()`; `web/RB-01/addons/vor.html`
- **Verification:** test
- **Derived:** yes

Derived (rb-vor interface v2.6, 3.17 and 4.2). `vorheartbeat` changes every 2 s while a channel is selected; only a change counts, not its value.
A receiver that was killed on a localizer left a bar in its last place, often the centre. The course of an ILS stays: it comes from the list. The
heartbeat says that the receiver runs, not that the signal is good. After the page is opened, the values of a dead receiver can look alive for up to 6 s.

### RB-HLR-DSP-205 — The station is the one the pilot chose

**While the receiver is on the channel the pilot chose, the VOR page shall show the name, and use the course and the magnetic variation, of
the station chosen, also when another station has the same channel.**

- **Parent:** none
- **Source:** `web/RB-01/addons/js/vor.js` `setFrequency()`, `stationByFreq()`, `vorStationByFreq()`
- **Verification:** test
- **Derived:** yes

Derived. The list has 14 VOR channels and 15 ILS channels with more than one station. The choice is kept until the page is loaded again.

### RB-HLR-DSP-210 — A switch to listen to the VOR

**While a receiver that can be listened to is on a VOR, the VOR page shall offer a switch that asks it to play or to stop, and shall show the
state the receiver reports, not the one asked for.**

- **Parent:** none
- **Source:** `web/RB-01/addons/js/vor.js` `listenVisible()`, `listenShown()`, `listenPress()`; RBP-003-10 of rb-platform
- **Verification:** test
- **Derived:** yes

Derived from a requirement of all repositories. rb-vor interface v2.5, 2.7 and 3.16: `voraudio` asks, `voraudioactive` answers. The receiver switches itself off at every start and every change of channel. When its
values have stopped (RB-HLR-DSP-200) the switch says NO DATA. A receiver without a sound device sends no `voraudioactive`, and there is no switch.

### RB-HLR-DSP-215 — The published identifier, to compare

**While the receiver is on a VOR channel, the VOR page shall show the published identifier of the chosen station in letters and in Morse, and of every
VOR of the list on that channel when none was chosen.**

- **Parent:** none
- **Source:** `web/RB-01/addons/js/vor.js` `vorIdentsByFreq()`; RBP-003-40 of rb-platform
- **Verification:** test
- **Derived:** yes

Derived from a requirement of all repositories. After a reload the page does not know which station of a shared channel was meant: one of two identifiers could be the wrong one, so it shows both.

### RB-HLR-DSP-220 — The page never says that a station is identified

**The VOR page shall not state that the station is identified, in any state.**

- **Parent:** none
- **Source:** `web/RB-01/addons/vor.html`; RBP-003-50 of rb-platform
- **Verification:** test
- **Derived:** yes

Derived from a requirement of all repositories. The pilot compares the sound with the letters and decides. "LISTENING" means that sound goes to the device, not that there is an identifier in it.
