# 5. RB-02 feed gaps of 1–3 s

**Found in the 2026-12-12 log. Availability. Cause not proven. Not built.**

## What happened
RB switched from `RB-SERIAL` to `NETWORK` 17 times over the 3 legs. 14 of these were in quiet
flight or on the ground (for example 10:49:35, 10:52:07, 11:00:36, 11:02:16, 14:54:04,
14:55:52, 15:01:15Z). The switch happens after `attitudeSerialTimeout` = 1 s without a valid
`$RBATT`. Only one gap reached the 3 s `attitude-serial-feed` alert (10:57:18Z). The baro
switched at the same moments (`$RBAIR`, 14:08:53 and 14:55:56Z).

`serialout_nmea1.txt` (282 951 lines) is clean: 131 090 valid `$RBATT`, 124 549 `$RBAIR`,
56 rejected (pitch > 90°, aerobatics only), 12 broken, 3 NUL-padded. Runs of 20 or more
non-valid lines happen only 3 times, all in aerobatics. So the quiet-flight gaps are
**missing time, not bad data**. The dump has no timestamps, so the gaps cannot be measured
there.

27 241 lines are RB-02 console text (`Traffic update 0 RYR990H …`) on the same line. Each burst is
at most 7 lines (294 bytes, about 25 ms at 115200), which is too short to explain a 1 s gap.

## Improvement
1. **Timestamp the DumpFile** (`serialInputReader`, `main/network.go`), so a flight shows whether
   the RB-02 stops sending or RB stops reading. **Postponed by the owner, 2026-12-30.** The owner's
   design: the receive time at the beginning of each line of the file, separated by a comma or
   another symbol. Not a second file with the times. To settle when it is built:
   - the symbol, and the clock: the time of the unit can jump when the GPS sets it;
   - a read can start or end in the middle of a sentence, so the time belongs to the line, taken
     when its first byte arrives, and not to each read;
   - the file is then no longer byte for byte what was received: `docs/http-api.md`, the tests in
     `main/serialinput_test.go` and the programs that read the file change with it.
2. Consider `attitudeSerialTimeout` 1 s → 2 s, or a hold before leaving `RB-SERIAL`, once 1
   shows the gap lengths.
3. rb-esp: keep console logging off the `$RBATT` UART in flight builds.
