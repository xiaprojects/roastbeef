# An aircraft disappears when only its transponder is still heard

Status (2026-12-29): **not corrected**, future work (owner, 2026-12-29). Found while working on
#272.

## Today

An aircraft has a Mode S transponder without ADS-B, and an external FLARM gives its position
(RB-HLR-TRF-075). When FLARM loses it and the transponder is still heard every second, it leaves
the outputs and comes back only later, as a target without a position. Measured with a temporary
Go test, one altitude reply a second:

| Last FLARM report | Still sent after it | Then missing from the radar output |
|---|---|---|
| With a speed (`$PFLAA`), so it is dead-reckoned | 24 s | 37 s |
| Without a speed (`$PFLAU` only) | 5 s | 56 s |

The FLARM output has the same gap. An aircraft that is near and still heard is not shown, without a
sign (FHA-TRF-1).

From reading the code, the same happens to an ADS-B or OGN aircraft that stops sending its position
while its transponder still answers. That case was not measured.

## Cause

`Position_valid` stays true after the last position, for as long as the target is in the table. A
Mode S reply moves `Last_seen` only when there is no position (`parseDump1090Message()`,
`main/traffic.go`), so the target ages, is no longer current (6 s, or 25 s dead-reckoned), and is
deleted at 60 s. The next reply creates it again, without a position.

## Proposal

When the position is too old to be sent and the altitude replies go on, make the target one without
a position: `Position_valid` false, `Last_seen` from the altitude. It then goes to the radar page
and to the bearingless selection (RB-HLR-TRF-230) at once.

## To settle first

- The distance estimated from the signal must be usable at that moment: it is only updated while
  the last source is 1090.
- The map and the traffic page keep a target by its last position: how they show the change.
- The registration, the callsign and the category must be kept.
- Whether a target that changes back and forth, with a poor FLARM reception, is confusing.

It needs its own issue, a requirement and tests for the three sources.
