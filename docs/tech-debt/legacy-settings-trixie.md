# Legacy Stratux settings on Raspberry Pi OS Trixie

Status (2026-12-19): **summary from reading the code, nothing was run on a unit.** It covers the
settings and commands of the legacy page (`http://192.168.10.1/`) that act on the operating
system. "Trixie" means the RB-01 image made by `image_build_rb/generate_rb_from_clean_sdcard.sh`:
Debian 13, NetworkManager, root overlay from `raspi-config`.

**Result:** the Wi-Fi settings and the system update upload do not work on Trixie. Static
IPs work only in part. Reboot, shutdown, restart, logs and the receiver switches work. The Wi-Fi settings fail together because
they share one function, so one migration fixes most of them.

Cost is relative effort, including tests:

- **None**: works as it is.
- **S**: one or two files, short check.
- **M**: a few files in the daemon or the image, check on a bench unit.
- **L**: daemon, image and web page together, full check on a bench unit.

## Wi-Fi and network

All the Wi-Fi rows go through `applyNetworkSettings()` in `main/networksettings.go`. It runs
`ifdown wlan0`, `overlayctl unlock`, writes four templates from `/opt/stratux/cfg/` under
`/overlay/robase/etc/`, then runs `overlayctl lock` and `ifup wlan0`. The Trixie image has no
`/overlay/robase` and uses NetworkManager instead of `ifup`, so nothing reaches the access point.

| Feature | File or script invoked | Compatible with Trixie | Costs of migration |
|---|---|---|---|
| Common Wi-Fi back end (needed by the rows below) | `main/networksettings.go`, `/sbin/overlayctl`, `ifdown` / `ifup`, `stratux-wifi.sh` | **No** | **L**: replace the templates with `nmcli`, keep the values in `/boot/firmware/rb/wifi.json`, apply them at boot |
| Wi-Fi name (SSID) | `wpa_supplicant_ap.conf.template` | **No** for the access point. The Bluetooth name uses the same setting and does change (`main/network.go`) | **S** after the back end |
| Security and passphrase | `wpa_supplicant_ap.conf.template` | **No**: the image keeps the passphrase set in the build script | **S** after the back end |
| Channel | `wpa_supplicant_ap.conf.template` (2.4 GHz, 1 to 11) | **No** | **S** after the back end; add the band, and fix the image's `band bg` with channel 44 |
| Country | `wpa_supplicant.conf.template`, `wpa_supplicant_ap.conf.template` | **No**: the image sets `IT` with `raspi-config` and in `cmdline.txt` | **S** after the back end: `raspi-config nonint do_wifi_country` |
| Stratux IP address and DHCP range | `interfaces.template`, `stratux-dnsmasq.conf.template` | **No** | **M**: address with `nmcli`, DHCP range in `dnsmasq-shared.d/dnsmasq.conf`, fixed `192.168.10.1` references |
| Mode: access point | `interfaces.template`, `stratux-wifi.sh` | **No** from the page; the image starts its own with `enable_accesspoint.sh` | Included in the back end |
| Mode: access point + client, client networks | `interfaces.template`, `wpa_supplicant.conf.template` | **No** from the page; NetworkManager can do it by hand | **M**: one NetworkManager connection per network; both must share one channel |
| Mode: Wi-Fi Direct and PIN | `stratux-wifi.sh`, `wpa_cli`, `wpa_supplicant.conf.template` | **No** | **L**; removing the option is **S** |
| Internet passthrough | `interfaces.template` (`iptables`), `stratux-dnsmasq.conf.template` | **No** from the page; `enable_accesspoint.sh` always turns on forwarding and NAT | **M**: switch the `dhcp-option=3` line in `dnsmasq-shared.d/dnsmasq.conf`, check NAT |
| Network import at first boot | `stratux-pre-start.sh`, `stratuxrun -write-network-config` | **No**: same back end, and the image does not create `.stratux-first-boot` | **S** after the back end |
| Connected clients list | `/var/lib/misc/dnsmasq.leases` in `main/network.go` | **Partly**: addresses still come from the ARP table; host names are lost if NetworkManager serves DHCP | **S**: also read the NetworkManager lease file |
| Static IPs for GDL90 | `stratux.conf`; `/etc/stratux-static-hosts.conf` | **Partly**: the daemon code works, but the DHCP range is now `.2` to `.200` (it was `.10` to `.50`), so a tablet can get the address of a static device | **M**: DHCP range, warning on save, hosts file on `/boot/firmware` |

## System, storage and updates

| Feature | File or script invoked | Compatible with Trixie | Costs of migration |
|---|---|---|---|
| Save settings | `/boot/firmware/stratux.conf` | **Yes**: the image keeps `/boot/firmware` writable | **None** |
| Persistent logging | `overlayctl disable` / `enable`, which calls `raspi-config nonint do_overlayfs` | **Yes** by design, through the RB wrapper `image_build_rb/root/sbin/overlayctl`; needs a reboot | **None** in the daemon; **S** to fix the wrapper's overlay detection |
| System update upload (`.deb`, `.sh`) | `/boot/firmware/StratuxUpdates/`, `stratux-pre-start.sh`, `overlayctl`, `dpkg` | **No** with the overlay on: the copy to `/overlay/robase/root/` fails and the update is aborted | **M**: use `/media/root-ro`, turn the overlay back on after the install, test both file types |
| Reboot, shutdown | `systemctl reboot`, `systemctl poweroff` | **Yes** | **None** |
| Restart application | `systemctl restart stratux` | **Yes** | **None** |
| Rebuild read-only partition (no button) | `/usr/sbin/rebuild_ro_part.sh` | **No**: the script is not in this repository | **S**: remove the endpoint |
| Download and delete logs | `/var/log/stratux.log`, `sensors_*.csv`, `stratux.sqlite` | **Yes**; lost at reboot with the overlay on, unless `/var/log` is on another disk | **None** |
| Time from GPS (automatic) | `date -s` | **Yes**: the image disables `systemd-timesyncd` | **None** |

## Hardware

| Feature | File or script invoked | Compatible with Trixie | Costs of migration |
|---|---|---|---|
| Minimum fan duty | `killall -SIGUSR1 fancontrol`, `fancontrol` | **Not used**: the RB image does not enable the service, and the Pi 5 Active Cooler is driven by the firmware | **S**: hide the field on RB hardware |
| 1090, OGN and AIS receivers | `dump1090`, `ogn-rx-eu`, `rtl_ais` in `/opt/stratux/bin/` | **Yes** | **None** |
| Serial outputs, GPS and tracker detection | `10-stratux.rules`, `/dev/serialout*`, `/dev/serialin` | **Yes** | **None** |
| OGN tracker configuration | serial port, `main/gps.go` | **Yes** | **None** |
| Pong firmware update | `/usr/bin/unzip`, `/tmp/updpong/util/updatepong.sh` | **Not verified**: the script comes inside the uploaded file | **S**: test with a Pong device |
| Region, AHRS orientation, G limits, gain, PPM, other switches | none, `stratux.conf` only | **Yes** | **None** |

## Suggested order

1. **Skip `applyNetworkSettings()` and hide the Wi-Fi fields on RB hardware (S).** The page stops
   accepting changes that have no effect.
2. **Build the NetworkManager back end (L)**, then SSID, passphrase, channel and country (S each).
3. **Fix the system update upload (M)**, or remove it in favour of the [OTA page](ota-improvements.md),
   which has its own open overlay problem.
4. **Add static IPs, internet passthrough and client networks (M each).** Remove Wi-Fi Direct unless someone
   uses it.

## To check on a unit

- **`overlayctl` may not see the overlay.** It looks for `/media/root-ro/overlay`, and the image
  script never creates `/overlay`. If that folder is missing, `unlock` and `lock` act on the running
  `/`, and `lock` tries to make it read-only. Check with `overlayctl status`.
- **Which program serves DHCP.** The image script sets `ipv4.method manual` and disables
  `dnsmasq.service`, but NetworkManager reads `dnsmasq-shared.d` only with `ipv4.method shared`.
  Check with `nmcli -f ipv4.method connection show AccessPoint` and `pgrep -a dnsmasq`.

The step-by-step plan is in [legacy-settings-migration.md](legacy-settings-migration.md). Manual
`nmcli` commands and the `wifi.json` proposal are in
[wifi-settings-trixie.md](wifi-settings-trixie.md).
