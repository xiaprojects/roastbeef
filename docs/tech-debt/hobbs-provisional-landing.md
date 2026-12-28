# Hobbs meter: a provisional landing can stay on the card for 5 minutes

Status (2026-12-28): **planned, no code.** Found while reviewing PR #310, which corrects #294.
Not observed on a unit or in flight. This file describes the code with PR #310 merged; without it
the wrong landing stays until the real one.

## The gap

`update()` in `main/hobbsmeter.go` writes the four landing fields of the open flight at the first
second below 50 km/h, before the 60 s that confirm a landing. If the speed comes back, PR #310 clears
them in memory and marks the log as changed. It does not save the file.

`ListenerFunc()` saves a changed log every 300 s, and at once when a flight closes. So:

1. The aircraft makes a touch-and-go: under 60 s below the threshold.
2. The periodic save falls inside those seconds, and writes the provisional landing to
   `settings/hobbsmeter.json`.
3. The speed comes back. `GET /settings/hobbsmeter.json` is right, because it answers from memory,
   but the file stays wrong until the next periodic save, 300 s after the wrong one.
4. A power cut before that save leaves the wrong landing in the file. Nothing corrects it later:
   after a restart the meter opens a new entry.

A clean shutdown is not affected, because `ShutdownFunc()` saves a changed log.

**How likely:** the save has to fall in the slow phase, about 20 s in 300 s (7 %) for a 20 s
touch-and-go, and the power has to fail in the 5 minutes after it. This is an estimate from the
constants, not a measurement.

## Effect

| Where | What is wrong |
|---|---|
| Logbook page | The flight is shown as landed at the touch-and-go, not as open |
| Start position (`main/lastposition.go`) | The touch-and-go place can be used until the first GPS fix, but only if no flight log has a more recent position. The fix quality stays 0, so it is not a valid position |
| Flight time | Not affected by this gap. As after any power cut, up to 5 minutes are missing |

Safety: low, as in #294.

## Options

| | Change | For | Against |
|---|---|---|---|
| **A** (proposed) | Hold the periodic save while a landing is not confirmed (`below > 0`) | The wrong landing is never saved by the timer. No extra writes. Two or three lines in `ListenerFunc()` | The save comes up to 60 s later, so a power cut can lose up to 6 minutes instead of 5 |
| B | Save as soon as the fields are cleared | Simple | One extra write for each touch-and-go, against the aim of sparing the SD card. The wrong landing is still on the card during the slow phase |
| C | Keep the provisional landing outside the entry until it is confirmed | The entry in flight never has a landing | Larger change. A shutdown within 60 s of a real landing loses it, unless `ShutdownFunc()` copies it |
| D | Leave it | No work | The gap stays |

For option A:

- `sinceSave` must keep its value while the save is held. Today it goes back to 0 at 300 s even when
  nothing was saved, which would delay the save by another 5 minutes.
- Without a GPS fix `update()` returns early and `below` does not move. If the fix is lost in the slow
  phase, the save is held until it returns. Set a limit, for example 60 s on the hold.
- With that limit, a lost fix can still save a provisional landing. That is a much rarer case.

## Acceptance criteria

1. A periodic save that falls due in a slow phase under 60 s does not write landing fields to the file.
2. When the speed comes back, the held save is done within 2 s, with an empty `landedTime`.
3. A real landing is saved when it is confirmed, as today.
4. A clean shutdown in the slow phase still saves the log.
5. A GPS loss in the slow phase does not hold the save longer than the limit.
6. The number of writes in a flight does not increase.

## Tests

The decision to save is inside `ListenerFunc()`, which sleeps on a real timer. Move it to a small
function that a test can call second by second, then test criteria 1 to 6 on a temporary file in
`main/hobbsmeter_test.go`. The test for criterion 1 must fail on the old code.

## Open

- The function owner chooses the option.
- It needs its own issue. #294 and PR #310 do not have to wait for it.
