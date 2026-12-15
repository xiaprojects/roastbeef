# 7. VOR dongle on tail hub port 4 drops

**Found in the 2026-12-12 journal. Hardware. Not fixed.**

## What happened
Only one device disconnected: `usb 1-1.4.4`, the RTL2838 on tail hub port 4 (serial
`rb:vor:0`, the dongle changed that day). Disconnects and re-enumerations, some with error −71
(`device not accepting address`, `descriptor read`):

| Time (Z) | Phase | Disconnects |
|---|---|---|
| 10:50:59–10:51:43 | taxi at Montemelino | 11 |
| 11:13:39–11:13:46 | touchdown at Delfina (11:13:45) | 5 |
| 15:04:44–15:04:46 | touchdown at Montemelino (15:04:54) | 2 |

No other boot of Dec 8–12 has any. The hub itself (`1-1.4`), the 1090 dongle on port 1
(`1-1.4.1`) and the T-Beam on port 2 (`1-1.4.2`) never disconnected, and 1090 kept receiving
through every window. Every event happens on a bump, so the cause is mechanical: the
dongle's plug, its extension cable, or the port 4 socket. It is not the hub supply.

## To do
Check the plug and the cable at port 4, fix it mechanically (strain relief), and tap-test on
the ground. Then check whether rb-vor rescans after a re-enumeration (it did not on 12-06,
see the flight-20261206 notes).
