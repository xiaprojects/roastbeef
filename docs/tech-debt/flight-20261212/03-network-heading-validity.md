# 3. EFIS heading used while wrong

**Found in the 2026-12-12 log. Safety. Built 2026-12-30 (#407, RB-HLR-ATT-580), not flown; the text below is from before.** Narrower than on the flight:
`AHRSMagHeading` now comes only from the internal magnetometer or a serial source
(RB-HLR-ATT-480), never from `NETWORK`. But `writeNetworkAttitude()` still publishes the EFIS
`heading_deg` as `AHRSGyroHeading` with a range check only (RB-HLR-ATT-440).

## What happened
On a `NETWORK` fail-over, `networkAttitudeNow()` (`main/attitudesource.go`) takes the
EFIS `heading_deg` as a valid heading. That heading comes from RB's own magnetometer through
mag-can-bridge. With the RB magnetometer unplugged, the G5 heading drifted freely:

| Leg | G5 heading − GPS track, level flight | Published by RB in NETWORK windows |
|---|---|---|
| L1 (mag still read via the bridge) | median +4°, p90 +13° | +8 … −2° |
| L2 | median −155°, −151 … −174° | −155 … −169° |
| L3 | median −76°, −60 … −97° (drifting) | −60 … −86° |

`mag_tx_heading_deg` was absent from the bridge in L2 and L3.

## Improvement
Accept `heading_deg` only while it can be trusted, for example:
- `mag_tx_*` fresh and valid on the bridge (the G5 has a magnetometer), or
- within N° of the GPS track (minus wind) in straight flight.
Otherwise publish the heading as Invalid, as RB-SERIAL does.

Requirement to add under RB-HLR-ATT. Related: owner decision §10 in
[attitude-source-priority.md](../attitude-source-priority.md) ("EFIS heading_deg accepted as
backup heading") needs revisiting with these numbers.
