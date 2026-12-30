# 10. Log hygiene

**Found in the 2026-12-12 journal. Maintenance. Not built.**

| Where | What | Improvement |
|---|---|---|
| bridge POST to `/bridge/float` (python[894], mag-can-bridge side) | 11 908 `Connection refused` lines in the 09:32–10:22Z ground session while stratux restarted, no backoff | Back off (1 s → 10 s) and log once per outage |
| rbvoice | stdout is buffered: every L1 alert line is stamped 11:00:51 in the journal | `PYTHONUNBUFFERED=1` or `flush=True` |
| RB-02 (rb-esp) | console text `Traffic update …` mixed into the `$RBATT` line (27 241 lines) | Console off the data UART (see item 5) |
| `DumpFile` | no receive timestamps | Time at the beginning of each line (item 5, postponed) |
| status `Build` | `b13da4bd…-dirty` only, no build date | Add build time (known: Build is not trustworthy) |
