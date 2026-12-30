# Projected path on the map

The cyan line on the RB-01 map starts at the aircraft and shows where it will be during the projection time, 1 minute unless changed, **if
ground speed and turn stay as they are**. At 120 kt it is 2 NM long. Requirement of all repositories: RBP-017 in `rb-platform`; here
RB-HLR-SIT-250 to -257. State: built, not flown.

> It is a projection, not guidance and not a clearance. It does not know wind in a turn, terrain, obstacles, airspace or other aircraft, and
> says nothing about altitude. No alert, guidance or voice uses it.

| The line | When |
|---|---|
| Straight, along the GPS track | The track turns slower than 2 degrees per second |
| Curved, to the side of the turn | From 2 degrees per second, until the turn is below 1 degree per second |
| Half a circle | A turn of 3 degrees per second, with 1 minute |
| A full circle | The turn passes 360 degrees within the projection time: the line ends there |
| Not there | No GPS fix, no new fix for 3 seconds, ground speed below 30 kt (back at 35 kt), 0 minutes, or the layer is off |

A mark crosses the line at each minute, and the number of minutes is at the end. When the marks would be closer than 12 pixels they are
left out: zoom in.

- **Hide it:** layer switch of the map, **My path**. The browser remembers it.
- **Projection time:** RB-01 settings, Hardware, **Projected Path**: 0 to 20 minutes (`Projection_Minutes`,
  [settings-reference.md](settings-reference.md)). Open the map again to see a change.

## How the turn is found

The slope of the GPS tracks of the last 5 seconds, each fix once, when its own track has come. So the line follows the start and the end of a turn a few seconds late.
`GPSTurnRate` of `/situation` is not used: it is 0 while an IMU is connected.

The limits 2.0 and 1.0 °/s come from recorded flights. With 1.0 and 0.5 °/s the line bent about 16 times per hour of cruise without a turn;
with 2.0 and 1.0 °/s, 2 to 3 times.

Code: `web/RB-01/js/projection.js` (the calculation, pure), `web/RB-01/plates/js/map.js` (the layer), `main/projection.go` (the setting).
Tests: `test/display/projection_check.js`, `test/display/test_map_projection.py`, `main/projection_test.go`.
