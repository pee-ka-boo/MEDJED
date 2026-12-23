#!/usr/bin/env bash
# range-egress.sh — put this host into online-range egress mode.
#
# The rule for range traffic: it leaves through CAUSEWAY's lane, never through
# the residential line and never through Clash. `on` stops the Clash service
# (its TUN otherwise hijacks every route), starts the CAUSEWAY user unit, and
# verifies the lane exit. `off` stops CAUSEWAY; `clash-on` restores Clash.
#
set -euo pipefail

ROOT=$(dirname "$0")/..
BIN=${MEDJED_BIN:-$ROOT/bin/medjed}
LANE=${MEDJED_LANE:-}
CLASS=${MEDJED_EGRESS_CLASS:-web}
SOCKET=${MEDJED_EGRESS_SOCKET:-$HOME/.local/share/causeway/run/control.sock}

lane_ip() { curl --proxy "${LANE:?Explicit proxy required}" -fsS --max-time 30 https://api.ipify.org; }
unit_active() { systemctl --user is-active --quiet medjed-causeway; }
clash_active() { systemctl is-active --quiet clash-verge-service; }
mihomo_up() { ip link show Mihomo >/dev/null 2>&1; }

if [[ $LANE == *@* || $LANE == *\?* || $LANE == *\#* ]]; then
    echo "Proxy credentials and query parameters are prohibited." >&2
    exit 2
fi

case "${1:-status}" in
on|verify)
    if [[ -z $LANE ]]; then
        echo "An explicit proxy without credentials is required." >&2
        exit 2
    fi
    ;;
esac

case "${1:-status}" in
status)
	printf 'causeway unit: %s\n' "$(unit_active && echo active || echo inactive)"
	printf 'clash service: %s\n' "$(clash_active && echo active || echo inactive)"
	printf 'mihomo tun:    %s\n' "$(mihomo_up && echo present || echo absent)"
	if unit_active; then
		"$BIN" egress status --class "$CLASS" --socket "$SOCKET" |
			python3 -c 'import json,sys; d=json.load(sys.stdin); print("lane node:    ", d.get("active_node"))'
		if [[ -n $LANE ]]; then printf 'lane egress:   %s\n' "$(lane_ip)"; fi
	fi
	;;
clash-off)
	sudo -n systemctl stop clash-verge-service
	for _ in $(seq 1 30); do
		mihomo_up || break
		sleep 0.5
	done
	if mihomo_up; then
		echo "clash-off: Mihomo interface is still present" >&2
		exit 1
	fi
	echo "clash stopped; Mihomo TUN absent"
	;;
clash-on)
	sudo -n systemctl start clash-verge-service
	echo "clash started"
	;;
on)
	"$0" clash-off
	"$BIN" egress start --socket "$SOCKET" >/dev/null
	printf 'range egress ready: %s (class %s)\n' "$(lane_ip)" "$CLASS"
	;;
off)
	"$BIN" egress stop --socket "$SOCKET" || true
	;;
verify)
	printf 'lane egress: %s\n' "$(lane_ip)"
	;;
*)
	echo "usage: $0 status|on|off|verify|clash-off|clash-on" >&2
	exit 2
	;;
esac
