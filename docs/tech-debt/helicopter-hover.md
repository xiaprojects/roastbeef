# RB-01 does not support a helicopter in a hover

Status (2026-12-30): **known limit, not worked on now**. RB-01 is made for aeroplanes.

A ground speed near zero does not mean "on the ground". Several functions take it so, and in a hover
they are wrong: some stop when they are needed, others are allowed when they should be refused. An
aeroplane in a strong headwind can come near the same limits.

The lists are from reading the code; nothing was tried. Line numbers of 2026-12-30.

## They infer "on the ground" or "not flying"

| Function | Where | Limit | In a hover |
|---|---|---|---|
| terrain alerts | `main/terrain.go:289` | 45 kt, or `Terrain_Alerts_MinSpeedKmh` | the phase is GROUND: no caution and no warning |
| spoken callouts | `main/callouts.go:217` | the same | no callout |
| Hobbs meter and logbook | `main/hobbsmeter.go:226` | 50 km/h (27 kt) | a hover is not counted, and one of 60 s closes the flight as a landing |
| AHRS trim | `main/ahrstrim.go:97` | 5 kt, and the airspeed if there is one | allowed in a hover |
| magnetometer swing on the ground | `main/magswing.go:261` and two more | the same function | allowed in a hover |
| pitot zero | `main/managementinterface.go:2654` | 5 kt | allowed in a hover: rotor wash and wind become the zero |
| OTA page, RB-01's own updates | `web/RB-01/plates/js/ota.js:169` | 10 km/h (5 kt) | an install is allowed in a hover |
| OAT check of the weather page | `web/RB-01/addons/js/weather.js:1073` | 30 kt | the ground check is shown |
| performance page | `web/RB-01/js/perfengine.js:60` | 50 kt | no segment is recorded |
| wind estimator | `web/RB-01/services/windestimator.js:58` | 40 kt true airspeed | no airspeed sample is taken |
| quorum offsets from a log | `main/quorumoffsets.go:125` | 40 kt | a hover is left out |

The first two matter most: the terrain alerts and the callouts are silent. Next come the four that are
allowed in the air: AHRS trim, magnetometer swing, pitot zero and OTA install.

The firmware update of a device (RB-02, RB-11) is not in the list because nothing refuses it, moving or
not: [usb-firmware-update.md](usb-firmware-update.md), item E.

## They only need a speed for their own calculation

No conclusion about the ground, but the function is missing in a hover, or keeps an old value.

| Function | Where | Limit | In a hover |
|---|---|---|---|
| flight path marker | `web/RB-01/plates/js/SixPackInstruments.js:913` | 30 kt, 35 to appear | hidden |
| track on the heading instrument | `web/RB-01/plates/js/SixPackInstruments.js:1057` | 5 kt | hidden |
| time to waypoints and airfields | `web/RB-01/plates/js/autopilot.js:410`, `web/RB-01/plates/js/airfields.js:190` | 10 kt | keeps the last speed above it |
| compass alignment with the GPS track | `web/RB-01/addons/js/magnetometer.js:692` | 5 kt | refused |
| GNSS diagnostics, track | `web/RB-01/addons/js/gnssdiag.js:201` | 3 kt | no track |

## For whoever takes it up

- One function of the daemon that says "on the ground", "flying" or "not known", used by all of the
  first list.
- What it can use besides the speed: the height above the terrain, a radar altimeter, the vertical
  speed, rotor or engine speed, or an aircraft type in the settings.
- "Not known" must keep the alerts on, and refuse what is only allowed on the ground.
