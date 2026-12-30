# Flight path marker, trend vectors and pitch ladder

Three cues on the RB-01 attitude plate, and the marker on the synthetic view too. They close
ranks 4 and 6 of the competitor gap list (`docs/product/competitor-features.md`). The pitch
ladder was redrawn at the same time, so that the marker and the ladder agree. The code
is in `web/RB-01/plates/js/SixPackInstruments.js`, `plates/attitude.html`,
`css/Attitude.css` and `plates/js/synthview.js`. Requirements: `RB-HLR-ATT-500` to `-550`,
`RB-HLR-SPD-240`/`-250`, `RB-HLR-ALT-210`/`-220`. Tests:
`test/display/test_flight_path_marker.py`, `test/display/test_trend_vectors.py`,
`test/display/test_synthview_trends.py` and `test/display/test_pitch_ladder.py`. The
synthetic view's vectors are `RB-HLR-SPD-260` and `RB-HLR-ALT-230`.

The marker and the trend vectors appear on the full attitude plate (`#/attitude`) and on the
synthetic view (`#/synthview`). The six-pack ball is too small for them. The attitude
overlay over the synthetic view is drawn on the camera's field of view, so the scene draws
its own marker, and the trend vectors sit beside the view's own readouts.

## Flight path marker (FPM)

A green ring with two wings and a tail, showing where the aircraft is going rather than
where it points.

| | Source | Damping |
|---|---|---|
| Up and down | flight path angle = atan(`GPSVerticalSpeed` / `GPSGroundSpeed`), both from the GPS | 1 s |
| Left and right | drift = `GPSTrueCourse` − (`AHRSMagHeading` + magnetic variation); centred when either is unknown | 1 s |

- **Scale.** On this plate the horizon moves 1 % of the plate's height for each degree of
  pitch. The marker uses the same scale in both directions. It rides a frame that moves and
  rolls exactly as the horizon does, so in level flight it sits on the horizon line at any
  bank. In a 1000 ft/min climb at 100 kt it sits 5.6° above the horizon.
- **Limits.** The marker stops at 20° of drift either side and at 25° above or below the
  aircraft symbol. While it is held there it turns grey.
- **No heading.** When `AHRSMagHeading` is invalid (the daemon's way of saying the
  heading is not available) or the magnetic variation is not known, the drift is unknown.
  The marker then shows the flight path angle only: it is centred across, its wings are
  removed and its ring is dashed. That way the centred position does not read as "no
  drift". When the heading comes back, so do the drift and the wings. This is the owner's
  choice of 2026-12-09, made instead of hiding the marker.
- **Hidden** when any of these is true:
  - the GPS has no fix;
  - the attitude is failed;
  - the ground speed is below 30 kt. Once hidden for speed, it comes back only at 35 kt
    (accepted by the owner, 2026-12-09).

**Synthetic view.** The marker is a sprite at the tip of the aircraft's own predicted path:
where the aircraft will be in `projection.seconds` (60 s by default). This is the same
point the dark path tube ends at (`docs/synthview-traffic-tubes.md`). The sprite keeps a
fixed size on screen and is drawn over the terrain, so a hill in front never hides it. It
needs no heading, because the scene draws the path along the track. It uses the scene's
height scale, so read it against the terrain, not as an angle: a marker against a ridge
means the path meets that ridge. It has the same fix and speed gate as the attitude plate.
To turn it off, set this in `settings/synthview.json`:

```json
"flightPathMarker": { "enabled": false }
```

If the key is absent, the marker is on.

## Pitch ladder

The ladder is drawn as HTML on the horizon's scale: 1 % of the plate's height per degree.

- A rung every 5°, with the tens long and numbered on both sides. There is no rung on the
  horizon line.
- It moves and rolls with the horizon, at right angles to it since 2026-12-30 (issue #387), so the rung for the present pitch sits on the
  aircraft symbol.
- It is clipped to a circle 28° of pitch in radius around the symbol. The clip does not
  roll, so the ladder never runs over the roll scale or the tapes.
- The six-pack ball uses the same ladder. The synthetic view's overlay hides it, as it hid
  the old one.

Until 2026-12-09 the ladder was an image (`css/AttitudePitch.png`, deleted on 2026-12-10
with the other attitude images) drawn at about 0.73 % per degree that did not roll. Read against it, the
aircraft symbol showed about 1.4 times the real pitch. The owner asked for the fix
(`RB-HLR-ATT-550`). `test_pitch_ladder.py`'s scale check reads the screenshot, so it also
judged the old image: at 1024×768 and 10° nose up, no rung was within 3 px of where the
15° and 20° rungs belong (the nearest were 9 and 7 px away).

## Trend vectors

Each vector is a magenta bar from the tape's pointer line (mid plate) to the value six
seconds ahead, on that tape's own scale.

| | Rate | Position | Blank under | Full scale |
|---|---|---|---|---|
| Speed | rate of the displayed speed (IAS or GS): the speed is smoothed over 1 s, then its derivative over 1.5 s | inner edge of the speed tape | 2 units (pilot's unit) in 6 s | 30cqmin: 50 units in 6 s |
| Altitude | the VSI strip's vertical speed (`globalVerticalSpeedFpm`), already smoothed by the daemon | on the altitude tape, between the VSI strip and the digits; thinner than the VSI bar | 100 ft/min, where the VSI digits blank | 30cqmin: 100 ft in 6 s, 1000 ft/min |

- A vector past full scale stops at 30cqmin and gets an arrowhead, like the turn rate vector.
- The speed vector is hidden while the source is the ground speed and the GPS has no fix.
  A change of source (IAS ↔ GS) restarts the rate, because the step between the two is not
  an acceleration.
- The altitude vector is hidden while the barometer is not current, because the tape it
  points along is then holding its last value.
- The altitude tape is very stretched (20 ft per tick), so the altitude vector pegs at
  1000 ft/min. On the 480 round panel, both vectors stay inside the circle at full length.

**Synthetic view.** The view has no tapes, only the GPS ground speed readout at the left and
the GPS altitude at the right. Each readout has its vector on its inner edge, from the
readout's middle (`synthview.js` `updateTrendVectors`, `css/SynthView.css`):

- The lengths, blanking and 30cqmin limit are the attitude plate's, so a trend is as long
  on both pages. Without a tape, the tip does not point at a label. Read the length.
- Speed: the rate of the ground speed shown, through the same filter. The view has no
  airspeed.
- Altitude: the same vertical speed as on the attitude plate. While the barometer is not
  current, this is the GPS rate. The readout is the GPS altitude, so the vector stays.
- No GPS fix: neither vector, as both readouts are GPS.
- On the 480 round panel, both vectors stay inside the circle at full length.

## Not verified

- Flight. The geometry and the gates are tested against the rendered page. Nobody has yet
  watched the damping, the 30 kt gate or the drift on the test aircraft.
- On units with no magnetometer the attitude plate always shows the vertical-only marker.
  How that reads in flight has not been checked.
