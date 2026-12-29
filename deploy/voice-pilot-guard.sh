#!/usr/bin/env bash
# Guard only: no activation, marker creation, config change, Docker command,
# or networking. Invoke only after acquiring the existing deploy lock.
voice_pilot_require_inactive() {
  local marker
  for marker in .voice-pilot.enabled .voice-pilot.transition .voice-pilot.rollback; do
    # Any presence, including malformed file or dangling symlink, denies deploy.
    # Never auto-remove, trust or parse pilot records at this boundary.
    if [[ -e "$marker" || -L "$marker" ]]; then
      printf '%s\n' 'Voice pilot maintenance is active or incomplete; verified pilot rollback is required before ordinary deployment/text topology changes.' >&2
      return 1
    fi
  done
}
