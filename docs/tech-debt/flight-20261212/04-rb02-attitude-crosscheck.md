# 4. RB-02 attitude: cross-check and return after fail-over

**Found in the 2026-12-12 log. Safety. Open, re-checked 2026-12-24.** The comparison now has a home:
the `quorum` package (#246) and [sensor-quorum.md](../sensor-quorum.md), whose phase 4 wires it
into the source selection (`main/quorum.go`, merged 2026-12-25 in #250, not flown). With **three**
listed sources a wrong one is now left and comes back only after 10 s of agreement, and a source's
mounting offset can be taken off the comparison (`Quorum_Offsets`), not off the display. With **two** sources the quorum
only raises a miscompare (owner decision 2 there), so the flight's case, RB-02 against G5, stays
open as its T1 (breaking the tie), and so does the return check below.

## What happened
1. **Divergence in aerobatics.** At the top of each manoeuvre the RB-02 pitch ran to 85–90°
   while the G5 read −10 … +34°:

   | Time (Z) | RB-02 pitch/roll | G5 pitch/roll |
   |---|---|---|
   | 14:04:57 | 86 / −47 | 23 / −155 |
   | 14:05:44 | 89 / −46 | 34 / −134 |
   | 14:52:06 | 90 / −61 | −10 / −59 |

   Then the RB-02 sent `|pitch| > 90` (56 sentences in `serialout_nmea1.txt`), `parseRBATT`
   rejected them, and RB fell back to `NETWORK` after 1 s. Before that, RB showed the wrong
   attitude for several seconds. Nothing compares the RB-02 with the G5.
2. **Return while still wrong.** `attitudeReturnHold` is 10 s with no plausibility check. At
   14:52:17Z RB switched back to the RB-02 while it read pitch +60° and the G5 read +2°. From
   14:52:17 to 14:52:50Z the error reached 58° in pitch and 36° in roll (about 35 s). After
   the L2 events (14:05:10, 14:05:56) it came back within 6–7° of the G5.
3. **Alignment.** RB-02 against the G5, `RB-SERIAL` active:

   | Leg | Ground pitch | Level pitch | Level roll |
   |---|---|---|---|
   | L1 | −4.8° | −5.2° | −1.2° |
   | L2 | −4.5° | −4.8° | −1.2° |
   | L3 | −4.3° | −4.2° | −2.3° |

   The offset is constant, so it is mounting. It needs caging (pitch/roll offsets), in RB-01 or on the
   RB-02.

## Improvement
- **Cross-check** `RB-SERIAL` against `NETWORK` when both are alive: if they disagree by more
  than X° for Y s, prefer the one that agrees with GPS (flight path, turn rate from track) or
  flag the attitude as degraded.
- **Return only when plausible**: return to a higher-priority source after the hold *and*
  when it agrees with the active one within X°.
- **Clamp, do not reject, near ±90° pitch?** To decide: the rejection is what saved L2/L3.
- RB-02 filter behaviour past 90° pitch belongs to rb-esp (Madgwick, Euler output).
- Attitude offsets for an external source (cage), from the settings.

To decide with the owner: X, Y, and whether the cross-check also covers `INTERNAL`.
