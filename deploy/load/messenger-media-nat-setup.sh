#!/usr/bin/env bash
# Sourced only after exact labelled topology verification in the hosted test.
# All privileged commands target a disposable namespace except creation/move
# of the two unaddressed, uniquely named veth ends. Never change host rules.
nat_cleanup_links(){
  if [[ "${nat_veth_created:-0}" == 1 ]]; then
    for end in "$nat_front" "$nat_client"; do
      if /usr/sbin/ip link show dev "$end" >/dev/null 2>&1; then
        /usr/sbin/ip -j -d link show dev "$end" | python3 -I -c 'import json,sys; v=json.load(sys.stdin); assert len(v)==1 and v[0].get("ifalias")==sys.argv[1] and v[0].get("linkinfo",{}).get("info_kind")=="veth"' "$project" || return 1
        /usr/bin/sudo -n /usr/sbin/ip link delete dev "$end" >/dev/null 2>&1 || return 1
      fi
    done
  fi
}
nat_setup(){
  [[ "$RUNNER_ENVIRONMENT" == github-hosted && "$GITHUB_ACTIONS" == true && "$project" =~ ^phara-media-ci-[a-f0-9]{12}$ ]]
  for binary in /usr/sbin/ip /usr/sbin/iptables /usr/sbin/sysctl /usr/bin/sudo /usr/bin/nsenter /usr/bin/readlink; do
    [[ -x "$binary" && "$(stat -Lc %u "$binary")" == 0 && "$(stat -Lc %a "$binary")" =~ ^[0-7]*[0145][0145]$ ]]
  done
  local pid ns host_ns; host_ns="$(readlink /proc/self/ns/net)"
  local -a namespaces=()
  local -a pids=("$sfu_pid" "$router_pid" "$client_pid")
  if [[ "$nat_sni" == 1 ]]; then pids+=("$mux_pid"); fi
  for pid in "${pids[@]}"; do
    [[ "$pid" =~ ^[1-9][0-9]+$ ]]
    ns="$(/usr/bin/sudo -n /usr/bin/readlink "/proc/$pid/ns/net")"
    [[ "$ns" =~ ^net:\[[0-9]+\]$ && "$ns" != "$host_ns" ]]; namespaces+=("$ns")
  done
  [[ "$(printf '%s\n' "${namespaces[@]}" | sort -u | wc -l)" == "${#pids[@]}" ]]
  [[ "$(docker inspect -f '{{.State.Pid}}' "$sfu")" == "$sfu_pid" && "$(docker inspect -f '{{.State.Pid}}' "$router")" == "$router_pid" && "$(docker inspect -f '{{.State.Pid}}' "$client")" == "$client_pid" ]]
  nat_front="pn${project: -10}r"; nat_client="pn${project: -10}c"
  if /usr/sbin/ip link show dev "$nat_front" >/dev/null 2>&1 || /usr/sbin/ip link show dev "$nat_client" >/dev/null 2>&1; then return 1; fi
  # Reverify namespace every time before a privileged operation.
  nat_run(){ local target="$1" expected="$2"; shift 2; [[ "$(/usr/bin/sudo -n /usr/bin/readlink "/proc/$target/ns/net")" == "$expected" ]] || return 1; /usr/bin/sudo -n /usr/bin/nsenter --target "$target" --net -- "$@"; }
  nat_router_run(){ nat_run "$router_pid" "${namespaces[1]}" "$@"; }
  nat_sfu_run(){ nat_run "$sfu_pid" "${namespaces[0]}" "$@"; }
  nat_client_run(){ nat_run "$client_pid" "${namespaces[2]}" "$@"; }
  nat_mux_run(){ [[ "$nat_sni" == 1 && "$(docker inspect -f '{{.State.Pid}}' "$mux")" == "$mux_pid" ]] || return 1; nat_run "$mux_pid" "${namespaces[3]}" "$@"; }
  # Internal Docker bridge static addresses and no default route before wiring.
  for v in nat_sfu_run nat_router_run nat_client_run; do
    [[ -z "$($v /usr/sbin/ip -4 route show default)" && -z "$($v /usr/sbin/ip -6 route show default)" ]]
  done
  if [[ "$nat_sni" == 1 ]]; then
    [[ -z "$(nat_mux_run /usr/sbin/ip -4 route show default)" && -z "$(nat_mux_run /usr/sbin/ip -6 route show default)" ]]
    [[ "$(nat_mux_run /usr/sbin/ip -o -4 addr show | awk '$4=="10.77.88.5/29" {print $2}')" =~ ^eth[0-9]+$ ]]
    nat_mux_run /usr/sbin/ip route add 198.18.0.2/32 via 10.77.88.3
  fi
  local back; back="$(nat_router_run /usr/sbin/ip -o -4 addr show | awk '$4=="10.77.88.3/29" {print $2}')"
  [[ "$back" =~ ^eth[0-9]+$ && "$(nat_client_run /usr/sbin/ip -o link show | wc -l)" == 1 ]]
  /usr/bin/sudo -n /usr/sbin/ip link add "$nat_front" type veth peer name "$nat_client"
  nat_veth_created=1
  /usr/bin/sudo -n /usr/sbin/ip link set "$nat_front" alias "$project"
  /usr/bin/sudo -n /usr/sbin/ip link set "$nat_client" alias "$project"
  [[ "$(/usr/bin/sudo -n /usr/bin/readlink "/proc/$router_pid/ns/net")" == "${namespaces[1]}" && "$(/usr/bin/sudo -n /usr/bin/readlink "/proc/$client_pid/ns/net")" == "${namespaces[2]}" ]]
  /usr/bin/sudo -n /usr/sbin/ip link set "$nat_front" netns "$router_pid"
  /usr/bin/sudo -n /usr/sbin/ip link set "$nat_client" netns "$client_pid"
  nat_router_run /usr/sbin/ip address add 198.18.0.1/30 dev "$nat_front"
  nat_client_run /usr/sbin/ip address add 198.18.0.2/30 dev "$nat_client"
  nat_router_run /usr/sbin/ip link set "$nat_front" up
  nat_client_run /usr/sbin/ip link set "$nat_client" up
  nat_client_run /usr/sbin/ip link set lo up
  nat_sfu_run /usr/sbin/ip route add 198.18.0.1/32 via 10.77.88.3
  # Router default-deny policies before forwarding; only the one client and
  # exact SFU/Caddy destinations are accepted. No external interface/default.
  nat_rule(){ nat_router_run /usr/sbin/iptables -w 2 "$@"; }
  for chain in FORWARD INPUT OUTPUT; do
    [[ "$(nat_rule -S "$chain")" =~ ^-P\ $chain\ (ACCEPT|DROP)$ ]] || return 1
  done
  nat_rule -P FORWARD DROP
  nat_rule -P INPUT DROP
  nat_rule -P OUTPUT DROP
  local -a destinations=(10.77.88.2 10.77.88.4)
  if [[ "$nat_sni" == 1 ]]; then destinations+=(10.77.88.5); fi
  for destination in "${destinations[@]}"; do
    nat_rule -A FORWARD -i "$back" -o "$nat_front" -s "$destination/32" -d 198.18.0.2/32 -m conntrack --ctstate ESTABLISHED -j ACCEPT
    nat_rule -A FORWARD -i "$nat_front" -o "$back" -s 198.18.0.2/32 -d "$destination/32" -m conntrack --ctstate ESTABLISHED -j ACCEPT
  done
  nat_rule -A FORWARD -i "$back" -o "$back" -s 10.77.88.2/32 -d 10.77.88.2/32 -m conntrack --ctstate ESTABLISHED -j ACCEPT
  local transport port destination destport
  local tls_entry='tcp 443 10.77.88.2 5349'
  if [[ "$nat_sni" == 1 ]]; then tls_entry='tcp 443 10.77.88.5 443'; fi
  for entry in 'udp 7882 10.77.88.2 7882' 'tcp 7881 10.77.88.2 7881' 'udp 3478 10.77.88.2 3478' "$tls_entry" 'tcp 19081 10.77.88.4 80'; do
    read -r transport port destination destport <<< "$entry"
    nat_rule -t nat -A PREROUTING -i "$nat_front" -s 198.18.0.2/32 -d 198.18.0.1/32 -p "$transport" --dport "$port" -j DNAT --to-destination "$destination:$destport"
    nat_rule -A FORWARD -i "$nat_front" -o "$back" -s 198.18.0.2/32 -d "$destination/32" -p "$transport" --dport "$destport" -m conntrack --ctstate NEW -j ACCEPT
    # SNI destination retains real client source; mux has a verified /32 route
    # back via router. Legacy paths retain their original narrowed SNAT.
    if [[ "$nat_sni" != 1 || "$destination" != 10.77.88.5 ]]; then
      nat_rule -t nat -A POSTROUTING -o "$back" -s 198.18.0.2/32 -d "$destination/32" -p "$transport" --dport "$destport" -j SNAT --to-source 10.77.88.3
    fi
  done
  # Only SFU→its own advertised address can hairpin media/embedded relay.
  # No browser access to the private relay range or database/control ports.
  for port in 7882 40000:40063; do
    nat_rule -t nat -A PREROUTING -i "$back" -s 10.77.88.2/32 -d 198.18.0.1/32 -p udp --dport "$port" -j DNAT --to-destination 10.77.88.2
    nat_rule -A FORWARD -i "$back" -o "$back" -s 10.77.88.2/32 -d 10.77.88.2/32 -p udp --dport "$port" -m conntrack --ctstate NEW -j ACCEPT
    nat_rule -t nat -A POSTROUTING -o "$back" -s 10.77.88.2/32 -d 10.77.88.2/32 -p udp --dport "$port" -j SNAT --to-source 10.77.88.3
  done
  nat_router_run /usr/sbin/sysctl -q -w net.ipv4.ip_forward=1
  PHARA_MEDIA_EXPECTED_NETNS="${namespaces[2]}"; PHARA_MEDIA_HOST_NETNS="$host_ns"
  export PHARA_MEDIA_EXPECTED_NETNS PHARA_MEDIA_HOST_NETNS
}
