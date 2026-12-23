#!/bin/bash
# Internet passthrough for the RB access point.
# Usage: rb-internet-passthrough.sh 0|1
#   1 = passthrough on: remove the "dhcp-option=3" line, so dnsmasq announces
#       the RB as default gateway and tablets reach the Internet through it.
#   0 = passthrough off: insert "dhcp-option=3" (empty gateway), so tablets
#       keep their mobile data for the Internet.
# RB_DNSMASQ_CONF overrides the file, for tests.
# Writes only the running /etc: no overlay handling, no AccessPoint restart
# (see docs/tech-debt/internet-passthrough.md).

CONF="${RB_DNSMASQ_CONF:-/etc/NetworkManager/dnsmasq-shared.d/dnsmasq.conf}"

case "$1" in
	0|1) ;;
	*) echo "usage: $0 0|1" >&2; exit 2 ;;
esac

if [ ! -f "$CONF" ]; then
	echo "$0: $CONF not found" >&2
	exit 1
fi

# Every dhcp-option=3 line, with or without a value (not dhcp-option=33 and the like).
sed -i -E '/^[[:space:]]*dhcp-option=3([[:space:]]*,.*)?[[:space:]]*$/d' "$CONF" || exit 1

if [ "$1" = "0" ]; then
	# Keep the new line off the end of a last line with no newline.
	if [ -s "$CONF" ] && [ -n "$(tail -c1 "$CONF")" ]; then echo >> "$CONF"; fi
	echo "dhcp-option=3" >> "$CONF" || exit 1
fi
exit 0
