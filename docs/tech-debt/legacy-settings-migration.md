# Migration plan: legacy Stratux settings to Raspberry Pi OS Trixie

Status (2026-12-19): **plan. Only the `overlayctl` wrapper exists; nothing here was run on a unit.**
What works today, feature by feature, is in [legacy-settings-trixie.md](legacy-settings-trixie.md).

Goal: the settings on the legacy page act on the Trixie image, which uses NetworkManager and the
`raspi-config` overlay, and survive a reboot.

Cost is relative effort, including tests: **S** one or two files, **M** a few files and a bench
check, **L** daemon, image and web page together.

| Step | Change | State | Cost |
|---|---|---|---|
| 1 | Overlay wrapper `/sbin/overlayctl` | **Wrapper done**, callers to update | S |
| 2 | Access point served by NetworkManager DHCP | To do | S |
| 3 | Wi-Fi name, passphrase, channel, country, IP address | To do | L |
| 4 | Internet passthrough Yes/No | To do | M |
| 5 | Static IPs | To do | M |
| 6 | Client networks (access point + client) | To do | M |
| 7 | System update upload | To do | M |
| 8 | Remove what is not migrated | To do | S |

Steps 1 and 2 come first: the others depend on them.

## 1. Overlay wrapper

`image_build_rb/root/sbin/overlayctl` keeps the old command names and translates them:

| Command | On Trixie |
|---|---|
| `enable`, `disable` | `raspi-config nonint do_overlayfs 0` / `1` |
| `unlock`, `lock` | remounts `/media/root-ro` read-write / read-only |

The daemon already calls `/sbin/overlayctl`, so **persistent logging needs no daemon change**.

Still to do:

- **Paths in the callers.** `main/networksettings.go` and `debian/stratux-pre-start.sh` write under
  `/overlay/robase`, which does not exist on Trixie. With the overlay on, use `/media/root-ro`.
- **Detection.** The wrapper tests for `/media/root-ro/overlay`, but the image script never creates
  `/overlay`. Without that folder, `unlock` and `lock` act on the running `/`. Use the test that
  `stratux-pre-start.sh` already has: `[ "$(findmnt -n -o FSTYPE /)" = "overlay" ]`.
- **`status`.** It looks for `/overlay/disable`, which `raspi-config` does not write, so it can
  report "enabled for next boot" when it is not. Look for `overlayroot=` in
  `/boot/firmware/cmdline.txt`.

## 2. DHCP from NetworkManager

Steps 4 and 5 edit `/etc/NetworkManager/dnsmasq-shared.d/dnsmasq.conf`. NetworkManager reads that
folder only when the connection uses `ipv4.method shared`, and
`image_build_rb/generate_rb_from_clean_sdcard.sh` sets `manual`.

1. On a unit, check what is in use: `nmcli -f ipv4.method connection show AccessPoint`.
2. Set `ipv4.method shared` in the image script, keeping the address `192.168.10.1/24`.
3. Check that a tablet gets an address in the range of `dnsmasq.conf`.

## 3. Wi-Fi settings

Replace the templates and `ifdown` / `ifup` in `applyNetworkSettings()` with `nmcli` on RB hardware.

| Setting | Command |
|---|---|
| Name | `nmcli connection modify AccessPoint 802-11-wireless.ssid "$SSID"` |
| Passphrase | `... wifi-sec.key-mgmt wpa-psk wifi-sec.psk "$PSK"` |
| Channel | `... 802-11-wireless.band bg 802-11-wireless.channel 6` (band and channel must match) |
| Country | `raspi-config nonint do_wifi_country IT` |
| IP address | `... ipv4.addresses 192.168.10.1/24`, plus `listen-address` and `dhcp-range` in `dnsmasq.conf` |

- Keep the connection name `AccessPoint`: `enable_accesspoint.sh` starts it by name.
- `nmcli` writes under `/etc`, which the overlay discards at reboot. Apply the values at every boot
  from `/boot/firmware/rb/wifi.json`, as proposed in [wifi-settings-trixie.md](wifi-settings-trixie.md).
- In Go, pass the values as separate `exec.Command` arguments, never through a shell string.

## 4. Internet passthrough Yes/No

Progress: [internet-passthrough.md](internet-passthrough.md).

The switch is the `dhcp-option=3` line in
`image_build_rb/root/etc/NetworkManager/dnsmasq-shared.d/dnsmasq.conf`. Option 3 is the default
gateway. With no value, dnsmasq does not announce one, so tablets keep using their own mobile data
for the Internet.

| Passthrough | Line in `dnsmasq.conf` | Effect on the tablet |
|---|---|---|
| **No** (today's image) | `dhcp-option=3` | No gateway: Internet stays on mobile data |
| **Yes** | `dhcp-option=3,192.168.10.1` | The RB-01 is the gateway: Internet goes through it |

Use the unit's own IP address in the **Yes** line if step 3 changed it.

When `WiFiInternetPassThroughEnabled` changes, the daemon:

1. Writes the line in `/etc/NetworkManager/dnsmasq-shared.d/dnsmasq.conf`, for the running system.
2. With the overlay on, runs `overlayctl unlock`, writes the same file under `/media/root-ro`, and
   runs `overlayctl lock`, so the choice survives a reboot.
3. Runs `nmcli connection up AccessPoint`. Tablets disconnect briefly and must renew their address.

Also needed for **Yes**:

- **NAT towards the Internet interface.** `enable_accesspoint.sh` covers `eth1` and `ap0` only. If
  the Internet arrives on `wlan0` or `eth0`, check that NetworkManager's `shared` mode adds the rule;
  if not, add it to the script.
- **The web page.** It shows the switch only in "AP+Client" mode. On RB hardware show it always,
  because the Internet can also arrive by cable or LTE.

**No** hides the gateway but does not block traffic: the script always turns forwarding on, so a
tablet with a manual gateway still gets through. To block it, make the forwarding follow the setting.

## 5. Static IPs

`StaticIps` is the list of addresses that always receive GDL90, for devices that do not use DHCP. It
is saved in `stratux.conf` and the daemon code still works. The effort is in the network around it,
because **the DHCP range has changed**:

| | Legacy Stratux | Trixie image |
|---|---|---|
| DHCP range | `.10` to `.50` | `.2` to `.200` |
| Free for static devices | `.2` to `.9`, `.51` to `.254` | `.201` to `.254` |

A device fixed at `192.168.10.60` was safe before. Now the RB-01 can give the same address to a
tablet, and both lose their connection.

1. **Choose the range.** Recommended: go back to `.10` to `.50` in `dnsmasq.conf`, so existing
   installations keep their addresses. The alternative is to move every static device above `.200`.
2. **Warn on save.** The daemon checks only the format of the address. Report one that is inside the
   DHCP range or outside the unit's network.
3. **Follow the unit's address.** If step 3 moves the unit to another network, the saved addresses no
   longer match: warn on the page.
4. **Named hosts file.** `main/network.go` also reads `/etc/stratux-static-hosts.conf`. It is on the
   read-only root, so move it to `/boot/firmware/rb/`, and keep reading the old path.
5. **Client names.** The daemon reads `/var/lib/misc/dnsmasq.leases`. NetworkManager keeps its leases
   in `/var/lib/NetworkManager/`; read that file too.

## 6. Client networks

Create one NetworkManager connection on `wlan0` for each entry in `WiFiClientNetworks`, and delete
those removed from the page. The access point shares the radio, so it must use the same channel as
the network joined by `wlan0`.

## 7. System update upload

In `debian/stratux-pre-start.sh`:

1. Copy the file to `/media/root-ro/root/` instead of `/overlay/robase/root/`.
2. After the install, turn the overlay back on with `overlayctl enable`. The script now only removes
   `/overlay/disable`, which has no effect on Trixie. Leave it off if `PersistentLogging` is on.
3. Test a `.deb` and a `.sh`, each with the overlay on and off.

## 8. Remove on RB hardware

- Wi-Fi Direct and its PIN.
- Minimum fan duty: the Pi 5 firmware drives the fan.
- `/roPartitionRebuild`: its script is not in the repository.

Until step 3 is ready, hide the Wi-Fi fields too, because they have no effect.

## Acceptance checks on a bench unit

Keep a cable or a local console connected: a wrong Wi-Fi setting cuts the wireless access.

| Check | Expected |
|---|---|
| `overlayctl status` with the overlay on and off | Matches `findmnt -n -o FSTYPE /` |
| Change name and passphrase, then reboot | Tablet joins with the new values |
| Passthrough **No** | Tablet has an address and no gateway; mobile data still works |
| Passthrough **Yes** | Tablet's gateway is the RB-01 and a web page opens |
| Reboot after each passthrough change | The choice is kept |
| Device with a static IP in the list, plus several tablets | Device receives GDL90; no tablet gets its address |
| Static IP inside the DHCP range | Page shows the warning |
| Upload a `.deb` with the overlay on | New version runs, and the overlay is on again |

## Decisions for the owner

1. DHCP range: back to `.10` to `.50` (recommended), or keep `.2` to `.200` and move the static
   devices.
2. Passthrough **No**: hide the gateway only, as today, or also block forwarding.
