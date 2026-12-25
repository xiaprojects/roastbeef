# Security

## Report a problem privately

**Do not open an issue or a pull request for a security problem.** Both can be read by others before there is a correction.

1. If the [Security tab](https://github.com/xiaprojects/roastbeef/security) of this repository has the button **Report a vulnerability**, use it.
2. If not, write to **info@xiaprojects.com**, with `SECURITY roastbeef` in the subject.

Write what you can of this:

- the version or the commit, and the hardware;
- what somebody could do with it, and from where: internet, the same network, a cable, the unit in their hands;
- the steps to see it, on your own equipment;
- whether it is already known to others, and how you wish to be named, if at all.

Leave out names, registrations, positions, flight logs and working passwords. If one of them is needed, say so first.

## What counts here

- a way in from outside the network of the unit: internet, Bluetooth, radio, USB;
- received data (traffic, NMEA, CAN, an addon) that crashes the daemon or runs a command;
- an update package or a file name that writes where it should not;
- a flight log, a recording, a position or a registration that reaches somebody who should not have it.

- **The network is the boundary.** The services on the RB-01 network have no password. That is known. A way in from outside that
  network is a security problem.
- Update packages are checked for damage, not signed. That is known.

**A wrong, old or missing value that looks valid is a safety problem, not a security problem.** Open an issue at once, with "safety" in
the first line, so that other pilots see it. If somebody could cause it on purpose, report it privately, as above.

Never try a security problem on an aircraft in flight, or on equipment that is not yours.

## Which versions

The latest release, if there is one, and the main branch. Older versions are not corrected: update.

## What happens then

The maintainer confirms the problem with you, corrects it, and publishes the correction together with a description of the problem.
Please wait for that before you write about it. There is no fixed answer time and no reward: this is a small project. If you hear
nothing, write again.
