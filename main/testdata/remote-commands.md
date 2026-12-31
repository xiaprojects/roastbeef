# Remote commands and the device hello

The reference for `$RBDSP` (the hello) and `$RBCMD` (the commands) in every RB-Avionics repository. Requirement:
[RBP-008](../requirements/RBP-008-remote-commands.md). If another document disagrees with this one, this one wins.

**State, 2026-12-31.** Built, on the main branch of each repository and in no release yet: the whole hello, the P1 commands in the RB-02 family, the
commands of RB-11, and RB-01, which reads the hello and sends commands from its page `#/addons/devicecommands`. The P2 and P3 commands of the RB-02 family are
planned: [RBP-021](../requirements/RBP-021-remote-commands-p2.md) is a draft for P2. Released today, rb-esp 1.7.4: the hello up to field 14, and no command.
**Bench test open:** no test with an RB-01 unit, an RB-02 or an RB-04 is reported ([packages and their state](rbp-008/README.md#the-packages)).

## Who does what

```text
            hello $RBDSP, confirmation and reasons $RBDIA
        ┌───────────────────────────────────────────────────┐
        ▼                                                   │
 RB-01 (settings page) ── $RBCMD, one serial port ──► RB-02 family, RB-11
        └──────────────── hello $RBDSP ─────────────►
```

| Part | Job |
|---|---|
| Device | Says what it is and what it obeys. Checks each command again, and confirms it |
| RB-01 | The only sender of these commands in the aircraft. Offers what the device obeys, asks the pilot to confirm, logs |
| PC on the device's USB | Sends any command, for the workshop |
| Wi-Fi | Never carries a command to a device. RB-01 never forwards one, to anybody |
| Bluetooth | The same today. **Planned, [RBP-014](../requirements/RBP-014-phone-remote-rb02.md):** a phone that is paired with an RB-02 without touch sends it these commands directly |

**The other direction**, planned: a knob or an RB-12 sends `$RBCMD` to RB-01 or an RB-02, to change what a display shows. Other names:
[display-control/interfaces.md](display-control/interfaces.md). A name of one table is never used in the other. The whole map: [device-commands.md](device-commands.md).

## Handshake

| # | Who | What | If it is missing |
|---|---|---|---|
| 1 | Device | Sends `$RBDSP` at the start and every 10 s | Older software: the user sets the model by hand |
| 2 | RB-01 | Sends its own `$RBDSP` every 10 s, on serial ports only. Devices ignore it today | Nothing changes |
| 3 | RB-01 | Keeps, for each port: product, software version, serial number, protocol version, groups | After 30 s of silence: "not available" |
| 4 | RB-01 | Offers a command if the product is in its row, the group is in field 16, **and** the protocol version is high enough | Not offered. The free text line still works |
| 5 | RB-01 | Sends one `$RBCMD` to one port | |
| 6 | Device | Confirms: `$RBDIA,0,SYS,<the line>` within 2 s | RB-01 shows "no answer". It does not repeat the command by itself |
| 7 | Device | If its own check refuses the action, says why: `$RBDIA,1,<component>,<reason>` | |

**Confirmed means understood, not succeeded.** `MAGCAL,GROUND` is confirmed at once; the calibration ends minutes later.

There is no session and no login. Either side can restart at any time, and the next hello repairs the picture.

## The hello

`$RBDSP,<1>,<2>,...,<18>*hh`. Fields are only added at the end. An unknown value is an empty field.

| # | Field | RB-02, 04, 05, 07, 09 | RB-11 | RB-01 |
|---|---|---|---|---|
| 1 | product line | 2, 4, 5, 7, 9 | 11 | 1 |
| 2 | display size | yes | empty | empty |
| 3 | **software version** of the product | yes | yes | yes |
| 4 | features, letters | yes | empty | empty |
| 5 | serial number | yes | yes | empty |
| 6, 7 | licence type, licence status | yes | empty | empty |
| 8 | uptime, s | yes | yes | yes |
| 9 | reset reason | yes | yes | empty |
| 10-14 | supply, screen, working sensors, free memory, SD space | yes | empty | empty |
| 15 | **protocol version** | yes | yes | yes |
| 16 | **command groups** it obeys, hexadecimal | yes | yes | 0 |
| 17 | chip: `esp32s3`, `esp32p4`, `esp32c3` | yes | yes | empty |
| 18 | image name: [which firmware file](#the-image-name) this is | yes | yes | empty |

- **Software version** is text to show. Never compare it: a build without a tag has a date there. The one exception, planned, is the firmware
  update of [RBP-010](../requirements/RBP-010-usb-firmware-update.md), and only for a version of exactly `N.N.N`, each part 0 to 9.
- **Protocol version** is a whole number, now 1. A device with version N obeys every command of its groups marked N or
  lower in the table below.
- **Groups** are needed because the product alone does not tell: only some RB-02 builds have a compass, and an RB-11 is
  either a sensor node or an engine node. A device that sends a hello but obeys nothing yet sends `0`.
- **Chip and image** say which firmware file fits the device: the firmware update over USB needs them. The display size and
  the letters do not tell it: 26 of the 80 templates of `rb-esp` (2026-12-27) share theirs with another one.
- Fields 15 to 18 come together, in one release: the first one after rb-esp 1.7.4. A text field holds letters, digits, `.`, `-` and `_` only.
- The sentence can be longer than 82 characters, as it is today. `$RBCMD` cannot.
- RB-01 ignores a hello of product 1: an RB-09 prints back every line it receives.

Example, an RB-02 with every group but the two of RB-11:
`$RBDSP,2,28,1.7.5,TMI,F412FA9C1E20,0,0,3600,1,12.31,ATT,7,183420,29812,1,27FF,esp32s3,RB-02-TOUCH-30hz-GPS-2.8-20MHz*hh`

| Bit | Group | Bit | Group |
|---|---|---|---|
| `1` | DISPLAY | `80` | PITOT |
| `2` | ALTIMETER | `100` | GPSPORT |
| `4` | INSTRUMENT | `200` | LINK |
| `8` | HEADING | `400` | BLUETOOTH |
| `10` | ATTITUDE | `800` | CALDATA |
| `20` | COMPASS | `1000` | ENGINE |
| `40` | BARO | `2000` | SYSTEM |
| | | `4000` | GAUGES |

RB-11 sensor node: `2BF0`, or `2AF0` without a GPS port. RB-11 engine node: `3000`. RB-11 with a knob: `0`. RB-04: `5001`.
RB-05: `1`. RB-09: `20D`. RB-02 and RB-07: by variant, from `201` to `23F`; COMPASS only in the images `GPS-2.8`, `GPS-2.8-TRK` and `MAG-2.8`. The image
`GPS-2.8-USBHOST` says `0`: its USB port is a host and reads no command.

### The image name

Field 18 is one text that names the firmware variant. The build makes it, as `RB_IMAGE_NAME` in `rb-esp` and `RS_TEMPLATE_NAME` in
`rb-remote-sensor`. To find the file for an update, compare it **whole** with the names of the files offered; do not take it apart.

| Part | Example | When |
|---|---|---|
| released name, without the version | `RB-02-TOUCH-30hz-GPS-2.8`, `RB-11-C3-EMS-K9` | always |
| pixel clock | `-18MHz`, `-19MHz`, `-20MHz` | `rb-esp`, only a display that is built for several clocks: 2.1, 2.8 and 4.0 |
| public build | `-public` | `rb-esp`, built without the closed sources: not a release |

- The released name is the one of the file, not always the one of the template: `BuildMachine-Template-RB-02-TOUCH-30hz-TRAFFIC-2.8.h`
  is released as `RB-05-TOUCH-30hz-TRAFFIC-2.8`.
- **The version is not in it** (field 3 has it), so that the name stays the same from one release to the next.
- **Empty means unknown**: a build made by hand, or `rb-esp` 1.7.4 and older. Ask the user which file is right; never guess it from the other fields.
- A released name is never changed and never used for something else: a device in the field would no longer find its update.
- Check the chip (field 17) too before writing a file.

## The command line

`$RBCMD,<command>[,<value>...]*hh`

1. Checksum mandatory. At most 82 characters with CR LF.
2. Capitals, exact names, `.` for decimals, exactly the number of values listed.
3. A value out of range is dropped, never limited to the nearest one. A line is obeyed whole or not at all.
4. Values are absolute, so a repeated setting does no harm. An **action** (marked A) runs each time.
5. An unknown command is dropped in silence.

## Commands

**Priority** is the order of work in the RB-02 family, and also the protocol version from which it obeys: P1 = version 1,
P2 = version 2, P3 = version 3. **RB-11 obeys its commands from version 1**; they are built today.
**Confirm** is the question on the RB-01 screen before sending.

Devices: **02** also means 07. **11S** is the RB-11 sensor node, **11E** the engine node. The device's own groups decide; this
column is the intention.

| Group | Command | Values | Does | Devices | Priority | Confirm |
|---|---|---|---|---|---|---|
| DISPLAY | `SCR` | screen code of `$RBDSP` field 11 | Shows a screen | 02 04 05 09 | P1 | no |
| DISPLAY | `LIGHT` | 0 to 100 | Backlight, %. 0 is dark | 02 04 05 09 | P1 | no |
| DISPLAY | `UNITSPD` | `KT` `KMH` | Speed unit | 02 09 | P1 | no |
| DISPLAY | `UNITQNH` | `HPA` `INHG` | QNH unit shown | 02 09 | P1 | no |
| DISPLAY | `UNITTEMP` | `C` `F` | Temperature unit | 04 | P2 | no |
| DISPLAY | `SCRDEF` | screen code | Screen at power-on | 02 04 05 09 | P2 | no |
| DISPLAY | `DEMO` | 0, 1 | Rotates the screens | 02 | P3 | no |
| ALTIMETER | `QNH` | 850 to 1100 | Altimeter setting, hPa. Turns the automatic one off | 02 | P1 | **yes** |
| ALTIMETER | `QNHAUTO` | 0, 1 | QNH from the GPS altitude | 02 | P1 | **yes** |
| INSTRUMENT | `ARC` | 8 whole numbers, [below](#the-speed-dial-arc) | Speed dial, whole. In effect from the next power-on | 02 09 | P1 | **yes** |
| INSTRUMENT | `GRESET` | none | A. Clears the G maximum and minimum | 02 | P2 | no |
| INSTRUMENT | `TIMER` | 1 to 3 | A. Restarts a timer | 02 | P2 | no |
| INSTRUMENT | `GSCALE` | 2 to 12 | G-meter scale | 02 | P3 | no |
| INSTRUMENT | `CLOCK` | yyyymmdd, hhmmss | Sets the clock, UTC | 02 | P3 | **yes** |
| HEADING | `HDG` | `MAG` `TRK` `GYR` | Heading source | 02 09 | P1 | no |
| HEADING | `GYROADJ` | 0 to 359 | Sets the gyro heading | 02 | P2 | **yes** |
| ATTITUDE | `CAGE` | none | A. Gyro calibration, held still | 02 11S | P1 | **yes** |
| ATTITUDE | `PANEL` | roll, pitch, yaw | Mounting correction, degrees, each -64 to 64 | 02 11S | P1 | **yes** |
| ATTITUDE | `FILT` | accelerometer, gyro, output | Filters, each 0 to 25 | 02 11S | P2 | **yes** |
| ATTITUDE | `PANELSET` | none | A. Mounting correction from the present position | 02 | P2 | **yes** |
| ATTITUDE | `GPSCOMP` | 0, 1 | GPS acceleration compensation. On RB-11, 0 empties roll and pitch | 02 11S | P3 | **yes** |
| ATTITUDE | `ATTCOMP` | 0 to 250 | Attitude compensation | 02 | P3 | **yes** |
| ATTITUDE | `LOOPMS` | 1 to 240 | Sensor loop delay, ms | 02 | P3 | **yes** |
| COMPASS | `MAGCAL` | `START` `GROUND` `LEVEL` | A. Starts a calibration: in flight, turned by hand, or level | 02 11S | P1 | **yes** |
| COMPASS | `MAGCAL` | `ACCEPT` `CANCEL` | A. Keeps the new calibration, or the old one | 02 11S | P1 | **yes** |
| COMPASS | `MAGMOUNT` | 0 to 47 | How the chip is mounted | 02 11S | P1 | **yes** |
| COMPASS | `MAGCAL` | `RESET` | A. Deletes the calibration | 02 11S | P2 | **yes** |
| COMPASS | `MAGSWING` | `START` `MARK` | A. Compass swing on N, E, S, W | 02 11S | P2 | **yes** |
| COMPASS | `MAGOFS` | -180 to 180 | Heading offset, degrees | 02 11S | P2 | **yes** |
| COMPASS | `MAGVAR` | -90 to 90 | Variation, degrees, east positive | 02 11S | P2 | **yes** |
| COMPASS | `MAGDIP` | -85 to 85 | Dip, degrees, down positive | 02 11S | P2 | **yes** |
| COMPASS | `MAGFILT` | 0 to 20 | Compass filter | 02 11S | P2 | **yes** |
| COMPASS | `MAGALIGN` | none | A. Aligns to the GPS track | 02 11S | P3 | **yes** |
| BARO | `BAROADJ` | -500 to 500 | Pressure correction. Pa on RB-11; on RB-02 the number of its Settings screen | 02 11S | P2 | **yes** |
| BARO | `BAROADDR` | 76, 77 | Barometer address, from the next power-on | 02 | P3 | **yes** |
| PITOT | `IASZERO` | none | A. Pitot zero. The device refuses it above 150 Pa | 02 11S | P2 | **yes** |
| PITOT | `IASFILT` | 0 to 25 | Airspeed filter | 02 11S | P2 | **yes** |
| GPSPORT | `GPSBAUD` | 0, 4800, 9600, 19200, 38400, 115200 | GPS port speed, 0 is off. Accepted on USB only | 02 11S | P2 | **yes** |
| LINK | `NMEAOUT` | 0, 1 | `$RBATT` and `$RBAIR` on USB | 02 09 | P1 | **yes** |
| LINK | `ATTRATE` | 2 to 100 | `$RBATT` rate, Hz. Back to 10 at power-on | 11S | built | **yes** |
| BLUETOOTH | `BT`, `BTGPS` | 0, 1 | Bluetooth; GPS over Bluetooth | 05, 07 with Bluetooth | P2 | **yes** |
| CALDATA | `CALIBRATION` | none | Reads the calibration: two `$RBDIA` lines | 11S | built | no |
| CALDATA | `MAG`, `AXIS` | `CALIBRATION=` and numbers with `;` | Writes back what was read | 11S | built | **yes** |
| ENGINE | `EMSBAR` | `CHT` or `EGT`, and 5 temperatures, [below](#the-engine-colour-bars-emsbar) | Scale and colours of the engine bars | 04 | P1 | **yes** |
| GAUGES | `EMSNUM` | `OILT` `OILP` `RPM` `MAP` or `VOLT`, and 4 limits, [below](#the-engine-numbers-emsnum) | Colours of an engine number | 04 | P1 | **yes** |
| ENGINE | `TCCAL` | probe, scale, offset | Correction of one temperature probe | 11E | built | **yes** |
| SYSTEM | `RESET` | `ALL`, serial number | A. Clears the settings | 02 04 05 09 11S 11E | P2 | **yes**, serial typed |
| SYSTEM | `OFF` | serial number | A. Off until the next power cycle | 02 04 05 09 | P3 | **yes**, serial typed |

Reading and writing the RB-11 calibration, value by value: `rb-remote-sensor/docs/protocol.md`.

### The speed dial, `ARC`

`ARC,<degree start>,<degree end>,<speed start>,<speed end>,<white>,<green>,<yellow>,<red>`. The four colours are **angles on the dial
in degrees, not speeds**: where each arc begins. The device drops the line unless all of this is true:

- degrees 0 to 360, and the end at least 30 after the start;
- speeds 0 to 400, in the unit shown, and the end at least 20 above the start;
- colours 0 to 360, white ≤ green ≤ yellow ≤ red, and green at least 15. Multiples of 15 draw an arc without a gap.

The first limits are not a matter of taste. In rb-esp 1.7.4 the drawing code divides by (end - start) / 30: less than 30 degrees, once
stored, is a division by zero at every start, and a unit without touch cannot be set back.

The dial is drawn once, at the start, but the needle uses the new scale at once. So the values are stored and used only **from the next
power-on**: numbers and needle must never disagree.

### The engine colour bars, `EMSBAR`

`EMSBAR,<CHT|EGT>,<scale bottom>,<scale top>,<green>,<yellow>,<red>`: whole degrees **Celsius**, whatever unit the display shows, because every
source sends Celsius. One line sets all the bars of a kind. A display needs two lines: one for the cylinder heads, one for the exhaust gas.

| Temperature | Colour |
|---|---|
| at or below `green` | white: not warm yet |
| above `green`, up to `yellow` | green |
| above `yellow`, up to `red` | yellow |
| above `red` | red |

So put the engine maker's **maximum** in `red`: the maximum itself is still allowed, one degree more is red.

- Limits: 0 to 400 for `CHT`, 0 to 1000 for `EGT`; the top at least 40 above the bottom; bottom ≤ green ≤ yellow ≤ red ≤ top. Otherwise the line is dropped.
- `green` equal to the bottom: no white band, everything up to `yellow` is green. `yellow` and `red` equal to the top: no yellow and no red inside the scale.
- Stored, and in effect at once: scale numbers, height and colour change together.
- Never set: the values of today. In Celsius: `CHT` 38, 204, 38, 165, 183 and `EGT` 399, 788, 399, 732, 788. **They belong to no engine.**
- The colours help the eye. RB-04 gives no alert, and it is not the required engine instrument.
- Oil, RPM, manifold pressure and voltage have a command of their own: [EMSNUM](#the-engine-numbers-emsnum).

**Examples.** Compare every number with the manual **of your engine, by type and serial number**, before you send it.

| Engine | Line | What the maker says |
|---|---|---|
| Rotax 912 UL, A, F | `$RBCMD,EMSBAR,CHT,40,170,40,135,150*16` | cylinder head: maximum 150 °C [1] |
| Rotax 912 ULS, S | `$RBCMD,EMSBAR,CHT,40,150,40,120,135*13` | cylinder head: maximum 135 °C [1] |
| Rotax 912, serial number with suffix **-01**, conventional coolant | `$RBCMD,EMSBAR,CHT,40,140,40,105,120*11` | the sensor in the head measures the **coolant**: maximum 120 °C [1] |
| Rotax 912, all of these | `$RBCMD,EMSBAR,EGT,400,950,400,850,880*1B` | exhaust gas: maximum 850 °C, 880 °C at take-off [2]; 880 °C [1] |
| Lycoming O-360 | `$RBCMD,EMSBAR,CHT,40,280,65,224,260*1E` | maximum 500 °F (260 °C); below 435 °F (224 °C) in high performance cruise; from 150 °F (65 °C) in continuous operation [3] |
| Lycoming O-360 | `$RBCMD,EMSBAR,EGT,400,900,400,900,900*13` | **no exhaust gas limit** in [3]: it is used to find the peak when leaning. So no yellow and no red |

- **Not from the maker:** the yellow of the three Rotax cylinder head lines, 15 °C below the maximum, and every scale bottom and top. They are a
  suggestion; the owner of the aircraft decides.
- O-360, more careful: 205 instead of 224. It is the maker's value for economy cruise and long life, 400 °F.
- The 912 has head sensors on cylinders 2 and 3 only. The bars of the others stay without a value.
- The 912 iS, 914, 915 and 916, and the IO-360 and TIO-360, are other engines: take their own manuals.

The [sources](#sources) are below.

### The engine numbers, `EMSNUM`

**Built** in `rb-esp` after 1.7.4, not yet run on a device. An RB-04 with it announces the group GAUGES (`4000`). To an older one RB-01 does not offer the
command, and an RB-04 that gets it is silent.

The screen always shows RPM and manifold pressure. The pilot changes the other two with the N and S zones, or with the knob: N oil temperature or oil
pressure, S outside temperature or voltage. The choice is stored. **A gauge that is not on the screen can be red and the display does not say so.**

`EMSNUM,<gauge>,<low red>,<low yellow>,<high yellow>,<high red>`. One line for each gauge.

| Value | Colour |
|---|---|
| below `low red` | red |
| below `low yellow` | yellow |
| from `low yellow` to `high yellow` | green |
| above `high yellow` | yellow |
| above `high red` | red |

A value **at** a limit is still inside it, as with `EMSBAR`.

| Gauge | Range | Unit |
|---|---|---|
| `OILT` | -50 to 200 | °C, always |
| `OILP` | 0 to 255 | whole numbers, as `$RBEMS` brings them. The examples are in psi |
| `RPM` | 0 to 9999 | 1/min |
| `MAP` | 0 to 255 | whole numbers, as `$RBEMS` brings them: the unit depends on the installation |
| `VOLT` | 0.0 to 40.0 | V, one decimal, always written |

- Limits: each value in the range of the gauge, and low red ≤ low yellow ≤ high yellow ≤ high red. Otherwise the line is dropped.
- **No limit on a side:** the end of the range. `RPM,0,0,2700,2700` has no low limit.
- **All four at the ends of the range: no colours.** The number is white, as if never set. This is how to clear a gauge.
- **No reading, no colour.** An empty field, or a source that stopped, is never green, yellow or red.
- **The limits of a gauge are stored also while it is not selected**, and are there when it is.
- A gauge that this software cannot show at all: confirmed, then `$RBDIA,1,<gauge>,not shown`. Nothing is stored.
- Stored, and in effect at once. The colours give no alert.

**Use the colours only with an RB-01 that sends an empty field for a missing sensor** (RBP-008-37, built 2026-12-30). Up to release 2.4.2 `$RBEMS` has `0` for a
sensor that is not fitted: with a low limit that is a false red.

**Examples.** The same warning: compare them with the manual of your engine, by type and serial number.

| Engine | Line | What the maker says |
|---|---|---|
| Rotax 912 UL, A, F | `$RBCMD,EMSNUM,OILT,50,90,110,140*40` | minimum 50 °C, normal about 90 to 110 °C, maximum 140 °C [1] |
| Rotax 912 ULS, S | `$RBCMD,EMSNUM,OILT,50,90,110,130*47` | the same, maximum 130 °C [1] |
| Rotax 912, all of these | `$RBCMD,EMSNUM,OILP,12,29,73,102*72` | minimum 0.8 bar (12 psi) below 3500 rpm; normal 2 to 5 bar (29 to 73 psi) above; maximum 7 bar (102 psi) [1] |
| Rotax 912, all of these | `$RBCMD,EMSNUM,RPM,0,1400,5500,5800*20` | idle at least 1400; continuous 5500; take-off 5800, for 5 minutes at most [1] |
| Lycoming O-360 | `$RBCMD,EMSNUM,OILT,-50,60,118,118*67` | maximum 245 °F (118 °C); not below 140 °F (60 °C) in continuous operation [3] |
| Lycoming O-360 | `$RBCMD,EMSNUM,OILP,25,55,95,95*4A` | idling 25 psi; normal operation 55 to 95 psi [3]. The -A4N and -F1A6 have other values |
| Lycoming O-360, -A and -C | `$RBCMD,EMSNUM,RPM,0,0,2700,2700*18` | rated 2700 [3] |
| 12 V system | `$RBCMD,EMSNUM,VOLT,12.0,13.0,14.8,15.5*5B` | **a suggestion, from no maker.** Take the values of your regulator and battery |
| clear a gauge | `$RBCMD,EMSNUM,MAP,0,0,255,255*0B` | |

- **Manifold pressure:** neither manual gives one limit for it. A limit comes from the propeller or the aircraft, and changes with the RPM.
- **Oil pressure depends on RPM, one set of limits does not.** Yellow at idle is normal on both engines. A Rotax at 5000 rpm with 1 bar is below its normal
  range and shows only yellow.
- **RPM:** a propeller can have a range to avoid in the middle. This command cannot show it. It does not count the 5 minutes either.
- After a cold start the oil pressure of a Rotax may pass the maximum for a short time [1]: red is then expected.

### Sources

Read on 2026-12-26: [1] Rotax Operators Manual 912 Series, edition 4 rev. 0, 2016, chapter 2. [2] Rotax Installation Manual 912 Series,
part 898642, edition 1, 2007, chapter 11.2. [3] Lycoming Operator's Manual O-360 and associated models, part 60297-12, 8th edition, section 3. Newer
editions can exist.

## Rules of RB-01

- **No limit by speed or flight state for now** (owner, 2026-12-25): the work is in the hangar and must be easy to test. What stops
  a mistake is the confirmation, which names the port, the exact line and what can go wrong. A speed check comes later:
  [RBP-009](../requirements/RBP-009-remote-command-speed-check.md).
- **The device keeps its own checks**, the same as its buttons have: `CAGE` not while rotating, `IASZERO` not with airspeed,
  `MAGCAL,START` takes samples only above 55 km/h, `RESET` and `OFF` only with the serial number.
- Only from the RB-01 screen, unless network clients are allowed there.
- A free text line goes through the same steps and always needs the confirmation.
- Every command sent is in the flight log, with a serial number cut to its last 4 characters: flight logs can go to the cloud.

## Adding a command

1. Add the row here: group, devices, range, priority. A new command raises the protocol version, unless the version it
   belongs to is not released yet.
2. Add it to the catalogue of RB-01, and to the parser of the device with its tests.
3. Never reuse a name with another meaning, and never change a released range.

## Differences to know

- **`MAGCAL,ACCEPT`:** RB-02 waits for it. RB-11 stores a good result at once and needs it only to end a swing early.
- **The end of a calibration:** RB-11 says it in `$RBDIA`, component `MAG`. RB-02 shows it only on its Setup screen
  ([open question 6](../requirements/RBP-008-remote-commands.md#open-questions)).
- **`PANEL`:** RB-02 takes decimals, RB-11 whole degrees only and drops `1.5`. RB-01 knows both.
- **Decimals:** RB-01 sends at most 2 (`TCCAL` scale 4, `VOLT` exactly 1). The devices read more.
- **Said, but with no effect to see:** `UNITSPD` and `UNITQNH` are obeyed and stored on every RB-02, 07 and 09, also where no screen shows a speed or a QNH.
  RB-11 confirms `MAGSWING,MARK` with no swing begun, and `MAGCAL,ACCEPT` with nothing to accept, and says no reason.
- **`MAG` and `AXIS`:** RB-01 checks how they are written, not the limits of each number. RB-11 drops a number out of its limits in silence: "no answer".
- **Mounting:** RB-02 has `MAGMOUNT`. RB-11 has that, and `AXIS` for both sensors.
- **Receive-only wire:** an RB-02 fed on its GPS input cannot answer there. RB-01 shows "no answer can be seen".
- **Several devices on one wire** all obey the same line. An address is reserved, `$RBCMD,@<serial>,...`, and not built.
