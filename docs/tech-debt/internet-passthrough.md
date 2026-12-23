# Internet passthrough: what is built and what is missing

The plan is §4 of [legacy-settings-migration.md](legacy-settings-migration.md). This file tracks
the steps taken towards it.

## Built (2026-12-23)

- `debian/rb-internet-passthrough.sh 0|1`, installed in `/opt/stratux/bin/` by `make optinstall`.
  It edits `/etc/NetworkManager/dnsmasq-shared.d/dnsmasq.conf`:
  - `1` (passthrough on) removes every `dhcp-option=3` line, so dnsmasq announces the RB as the
    gateway.
  - `0` (passthrough off) leaves exactly one `dhcp-option=3` line, with no gateway.
  - It exits with 2 for a wrong argument and 1 if the file is missing. `RB_DNSMASQ_CONF` points it
    at another file, for tests.
- `main/networksettings.go`: when `WiFiInternetPassThroughEnabled` changes,
  `setWifiInternetPassthroughEnabled` runs the script in a goroutine and logs the result.
- `main/networksettings_test.go` runs the real script on a temporary file.

Not tried on a bench unit.

## Missing

1. **Apply the change.** dnsmasq reads the file only when NetworkManager starts `AccessPoint`. The
   new value is used after `nmcli connection up AccessPoint`, which disconnects tablets briefly, or
   after a reboot.
2. **Keep it across a reboot.** The script writes the running `/etc`, which the overlay discards
   when it is on. Two options:
   - write under `/media/root-ro` too, between `overlayctl unlock` and `overlayctl lock`;
   - run the script at every boot from the saved setting, before `enable_accesspoint.sh` starts
     the AP.
   Until then, after a reboot the setting can say **Yes** while the file says **No**.
3. **Apply at boot.** Even with the overlay off, nothing re-applies the setting after an image
   update replaces `dnsmasq.conf`.
4. **Legacy path still runs.** Saving the setting also runs `applyNetworkSettings`, which calls
   `ifdown`/`ifup wlan0` and writes the old Stratux templates under `/overlay/robase`. That does not
   work on Trixie ([legacy-settings-trixie.md](legacy-settings-trixie.md)).
5. **NAT towards the Internet interface.** `enable_accesspoint.sh` adds `MASQUERADE` for `eth1`
   and `ap0` only. Check `wlan0`, `eth0` and LTE.
6. **No does not block.** `enable_accesspoint.sh` always turns on `ip_forward`, so a tablet with a
   manual gateway still reaches the Internet. Owner decision 2 in the plan: hide only, or also block.
7. **Web page.** The switch is shown only in "AP+Client" mode. On RB hardware it should always
   show, because the Internet can also arrive by cable or LTE.
8. **Unit IP.** With passthrough on, dnsmasq announces its own `listen-address`, so a changed unit
   IP needs no change in this file. Check it once step 3 of the plan (Wi-Fi settings) is built.
9. **Bench checks.** The passthrough rows of the plan's acceptance table.
