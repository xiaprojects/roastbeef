# V-speeds and speed arcs

The pilot types the speeds of the flight manual once. RB-01 then draws their letters on every speed it shows, and makes the coloured arcs of
the speed gauge from them.

**State:** built 2026-12-30 (issue #324), tested in a browser. Not tried on a unit or in flight.

> **On `GS` the letters and arcs do not apply.** They are airspeeds. Without a pitot sensor RB-01 shows the GPS ground speed, labelled `GS`, and the marks stay
> on the screen: with 20 kt of tailwind they look right while the airspeed is 20 kt lower.

## The data

`aircraft.json`, edited in Settings > Aircraft > *V-Speeds*:

```json
"vSpeeds": [
    { "name": "Vs", "kt": 60, "show": true },
    { "name": "Vg", "show": true }
]
```

| Key | Meaning |
|---|---|
| `name` | 1 to 4 characters. Offered: Vs0, Vs, Vmc, Vr, Vx, Vy, Vyse, Vg, Va, Vfe, Vno, Vne; or a free one |
| `kt` | knots IAS, 20 to 400. The display converts it to its unit |
| `show` | `false` hides the letters. The speed still counts for the arcs |

`Vg` has no speed of its own: it is `bestGlide.speedKt`, so there is one best glide speed. The delivered list is empty. A list that is missing, or an entry that
cannot be used, is left out and changes nothing else.

**Save refuses**, with the reason: a speed out of range, no name, the same name twice, or a wrong order. The order, for the speeds that are there: Vs0 < Vs < Vno < Vne;
Vs < Vfe < Vne; Vs < Va < Vne; Vs < Vx ≤ Vy < Vne.

## What is drawn

The letters are without the V: `X`, `Y`, `NE`. Vne is red, Vyse blue, the others white.

| Display | Marks |
|---|---|
| Speed gauge, also in the six-pack | a tick across the arcs, and the letters beside it. With no room there they stand further in, with a line to the tick |
| Attitude page, speed tape | a tick and the letters right of the colours. The tape ends at 400 units |
| G5 viewer, speed tape | the same |
| Synthetic view | a scale beside the speed, 50 units up and down, with the arc colours. Only with at least one V-speed and a GPS fix. That speed is always `GS` |

| Gauge, 480x480 | Attitude, 800x480 | Synthetic view, 480x480 |
|---|---|---|
| ![Gauge](images/v-speeds/gauge-round.png) | ![Attitude](images/v-speeds/attitude.png) | ![Synthetic view](images/v-speeds/synthetic-view-round.png) |

The speeds in the pictures are invented, of no aircraft.

Speeds close together go side by side, or share one label (`X/Y`); each keeps its own tick.

The attitude tape has one colour for each step of 10 units, so its other colours can start up to 5 units early or late. **Red starts exactly at Vne** (at the threshold of the
last arc). The letters are exact.

## The arcs

*Fill from V-speeds*, in Settings > Aircraft > *Arcs*, replaces all the arcs, after a question. Nothing is stored before Save. It needs Vs, Vno and Vne.

| Arc | From | To | Needs |
|---|---|---|---|
| White | Vs0 | Vs | Vs0 and Vfe |
| Green | Vs | Vno | |
| Yellow | Vno | Vne | |
| Red | Vne | a mark of 5° | |
| White, thin, over the green | Vs | Vfe | Vs0 and Vfe |

The thin arc has `"thin": true` and `"thresholdEnd"`. The tapes leave it out. A speed outside the dial ends its arc at the end of the dial.

**The arcs do not follow by themselves:** after a change of a V-speed, the unit or the dial, press the button again. The letters do follow.

## Limits

- The spoken speed warnings have limits of their own, and nothing compares the two: [tech-debt/voice-alerts.md](tech-debt/voice-alerts.md).
- The marks do not change with weight, altitude or flaps, and raise no alert.
- An RB-01 page older than this one draws the thin arc as a full one.
- The digits of the speed cut the decimals, so they can read 1 less than the letters beside them.

## Code and tests

`web/RB-01/js/vspeeds.js` is pure and does all the arithmetic; the pages only draw. `node test/display/vspeeds_check.js` checks it without a browser,
`test/display/test_vspeeds.py` checks the pages against the needle and the pointers. Requirements RB-HLR-SPD-280 to -350.
