# Power budget

Use this page to size the aircraft supply, the 12 V → 5 V converters, the fuse and the
wiring for an RB-01 + RB-06 installation. Figures come from the owner, measured on a real
aircraft installation (reported 2026-12-02).

## Measured: whole installation at 12 V

Configuration measured:

- 2 × Raspberry Pi 5: one runs RB-01, the other RB-06
- 2 × Waveshare 8DP2 display (the round and rectangular displays draw the same)
- every feature on except the LLM

| Condition | Current at 12 V | Power |
|---|---|---|
| Normal operation | **2.5 A** | ~30 W |
| Heavy tasks | **3.0 A** | ~36 W |

The LLM was off, so its draw is not included.

## Per-device estimate at 5 V

The devices themselves run at 5 V. The owner's per-device figures:

| Device | Qty | Current at 5 V, each | Power, each | Power, total |
|---|---|---|---|---|
| Raspberry Pi 5 (**to be confirmed**) | 2 | ~2 A | ~10 W | 20 W |
| Waveshare 8DP2 display | 2 | 800 mA | 4 W | 8 W |
| RTL-SDR dongle: active | 2 | up to 300 mA | up to 1.5 W | 3 W |
| RTL-SDR dongle: off | — | 5 mA | 0.025 W | — |
| LTE internet connectivity | 1 | 400 mA | 2 W | 2 W |
| T-Beam transmitter (FLARM/OGN) | 1 | 250 mA | 1.25 W | 1.25 W |
| GPS u-blox | 1 | 10 mA | 0.05 W | 0.05 W |
| **Sum** | | **~6.9 A** | | **~34 W** |

This example has two RTL-SDR dongles (1090 MHz and VOR/radio, as on the reference aircraft).
Add 1.5 W for each extra active dongle. A dongle that is off draws almost nothing.

Through 12 V → 5 V converters at about 90 % efficiency, ~34 W at 5 V takes about **38 W
(3.2 A) at 12 V**. The estimate (30-40 W) agrees with the measurement (30-36 W). Most of
the margin is in the Pi 5 figure, which is still to be confirmed.

## Sizing notes

- **Size for the heavy-task figure**, not the normal one: 3 A at 12 V for this configuration,
  plus the extra dongles and accessories you add.
- **5 V side:** about 7 A in total. Each Pi 5 needs its own 5 V / 5 A supply (Raspberry Pi 5
  product brief). Do not run several devices from one Pi's USB ports when you can give them
  their own supply, such as the powered USB hub for the dongles.
- **Bus voltage:** with the engine running, the reference aircraft's 12 V bus sits at
  13.8-14.8 V, so the current drawn from the bus is a little lower than at 12 V. The figures
  above were not measured on a 24 V aircraft.
- Fuse rating and wire gauge are still for the installer to choose from these figures and the
  converters used.

## Open items

- Measure the Raspberry Pi 5 current on its own (estimated ~2 A at 5 V).
- Measure the draw with the LLM on.
