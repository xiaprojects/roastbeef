# Installer checklist: hazards, electrical load, interference, cooling

Written 2026-12-30 from FAA AC 43.13-2C (29 July 2026), §3.8–3.11, §12.7 and §12.8 (certification point C10). For the person who fits an RB-01, with or
without an RB-02, in an aircraft where that is allowed. It helps to do and to record the work. **It is no approval**, and it does not
replace the aircraft maker's data or the authority's rules. In Europe, CS-STAN Issue 4 still names the older edition 2B: ask which one applies.

Figures marked *RB* are ours. Where one is missing, it says so: do not guess it.

## 1. Before you start

- [ ] The unit is **supplemental**: every instrument the aircraft must have stays in place and works without RB-01 (`fha.md` §1, A1).
- [ ] The backup of attitude, altitude and airspeed does not take its power from RB-01, and there is a magnetic compass (§12.7.2).
- [ ] The autopilot output and the switch outputs are **not connected** (`fha.md` §1, A5).
- [ ] The software version and build are written down from the OTA page.
- [ ] Boards are handled with protection against static electricity (§12.7.1).

## 2. Hazards (§3.11)

Answer each one in writing. A "yes" in the first two stops the installation until it is solved.

| # | Question | Answer |
|---|---|---|
| 1 | Does it disturb equipment that is essential for the flight? (§3.11.7.1) | |
| 2 | Can a probable failure of it cause a hazard that is not reduced to a minimum? (§3.11.7.3, .4) | |
| 3 | Does it disturb equipment that is not essential? Then: how does the pilot get to know? (§3.11.5) | |
| 4 | Dark display, wrong value, restart in flight: does the pilot know which instrument to use then? | |
| 5 | Can the pilot switch it off in flight without losing anything required? | |
| 6 | Does a display, a cable or an antenna hide an instrument, touch a control or block the way out? | |

What can go wrong inside RB-01 is in [fha.md](fha.md).

## 3. Electrical load (§3.8, §3.9)

- [ ] Load analysis done for the worst case, usually night: what the aircraft takes already, plus the figures below, against what the generator gives.
- [ ] It also covers the generator failed, on the battery alone: how long, and what is switched off first.

| Load at 12 V | Current | |
|---|---|---|
| Two Pi 5 (RB-01 and RB-06), two displays, normal | 2.5 A | *RB*, measured |
| The same, heavy tasks: **size for this one** | 3.0 A | *RB*, measured |
| RB-01 alone with one display | not measured | measure it at the installation |
| 24 V aircraft | not measured | |

Details per device: [power-budget.md](../hardware/power-budget.md).

- [ ] Own circuit breaker of the "trip free" type, or fuse, in the supply line from the bus, within reach in flight and labelled (§3.8.6.1).
- [ ] Its rating protects the **wire** (§3.8.6.2). Rating and wire: chosen and written down by the installer, RB gives none.
- [ ] The master switch cuts it off (§3.8.6.3).
- [ ] 5 V supply of 5 A for each Pi 5, near the unit. The dongles have their own supply, not the Pi's USB ports.
- [ ] It works over the whole voltage range of the bus: taxi, take-off, cruise, landing (§3.9.1). *RB*: 13.8 to 14.8 V seen in flight.
- [ ] After a short loss of power, as at engine start, it starts again by itself. Time until the attitude is back: ______ s.
- [ ] Wires above or level with fuel and oil lines, 6 inches (15 cm) away where possible; clamps where it is 1/2 to 2 inches (§3.8.7.2).
- [ ] Wires leave room for shock-mounted units to move (§3.8.8). Bonding jumpers short, 0.003 ohm at most (§3.8.9).

## 4. Interference (§3.10)

RB-01 has no laboratory test for this (DO-160 §21 is roadmap Step 8), so the test on the aircraft must be the **full** one (§3.10.3).

**Set-up:** away from buildings and other aircraft; no ground power; all breakers in; every bus powered; doors and hatches as in flight.

**On, all at once:** both displays at full brightness, Wi-Fi, LTE if fitted, every radio dongle, the FLARM or OGN transmitter.

Compare each system with RB-01 **off and then on**:

| System | What to look for | Off | On |
|---|---|---|---|
| VHF radio, on the frequencies you use and across 118–137 MHz | noise, squelch that opens, shorter range | | |
| VOR, localizer, glide slope | flag, moving needle | | |
| GPS of the aircraft | fewer satellites, weaker signals, lost fix | | |
| Transponder | replies, altitude | | |
| Magnetic compass and other magnetometers | a change of heading, also when the display or the fan starts | | |
| EFIS, attitude, air data | flags, jumps | | |
| Autopilot, if fitted | any movement | | |
| Intercom and audio | whine, clicks | | |
| ELT | not set off | | |
| Engine instruments | jumps | | |

Then the other way: transmit on VHF and with the transponder, run fuel pump, flaps and strobes, and watch RB-01 for restarts, a lost
sensor, a lost GPS fix or a heading that jumps.

- [ ] The compass was swung again with RB-01 on, and the deviation card is up to date.

## 5. Cooling and place (§12.8)

- [ ] The Raspberry Pi 5 Active Cooler is fitted: it is **mandatory** (*RB*).
- [ ] Air can reach the fan and leave the unit. Nothing behind the panel blows warm air at it.
- [ ] Cooling test: on the ground, closed cockpit, sun, displays at full brightness, 60 minutes or until the temperature is steady. The highest `CPUTemp` of
      the status page: ______ °C, with ______ °C outside.
- [ ] The pilot knows what an overheated unit does. **RB-01 gives no alert for a high temperature or a stopped fan**: a lost unit is a dark or frozen
      display.
- [ ] The Pi 5 is specified from 0 to 70 °C, so **a cold start below 0 °C is outside its limits**
      ([platform-assessment.md](hardware/platform-assessment.md)). Write it in the pilot's notes.
- [ ] Highest altitude of the aircraft: ______ ft. RB-01 has no altitude or vibration test.

## 6. Record

| | |
|---|---|
| Aircraft type and serial number | |
| Units, serial numbers, software version and build | |
| Breaker, wire size, current measured at the bus | |
| Weight and balance changed: weight, arm | |
| Interference test: date, result, what is limited | |
| Cooling test: date, highest temperature | |
| What the pilot was told (limitations) | |
| Date, name, signature, legal basis of the change | |
