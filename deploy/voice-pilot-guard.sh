#!/usr/bin/env bash
# Guard only: no activation, marker creation, config change, Docker command,
# or networking. Invoke only after acquiring the existing deploy lock.
presence_private_require_inactive() {
  local marker
  for marker in .presence-private.enabled .presence-private.transition .presence-private.rollback; do
    if [[ -e "$marker" || -L "$marker" ]]; then
      printf "%s\n" "Private Presence is active or incomplete; reviewed same-schema Presence continuation or disable is required before ordinary deployment." >&2
      return 1
    fi
  done
}
voice_pilot_require_inactive() {
  presence_private_require_inactive || return 1
  local marker
  for marker in .voice-pilot.enabled .voice-pilot.transition .voice-pilot.rollback .voice-regular.enabled .voice-regular.transition .voice-regular.rollback .schema-maintenance.transition .schema-maintenance.recovery; do
    # Any presence, including malformed file or dangling symlink, denies deploy.
    # Never auto-remove, trust or parse pilot records at this boundary.
    if [[ -e "$marker" || -L "$marker" ]]; then
      if [[ "$marker" == .schema-maintenance.* ]]; then
        printf '%s\n' 'Numbered schema maintenance is active or incomplete; verified target continuation or explicit database recovery is required.' >&2
      else
        printf '%s\n' 'Voice maintenance is active or incomplete; verified voice rollback is required before ordinary deployment/text topology changes.' >&2
      fi
      return 1
    fi
  done
}
