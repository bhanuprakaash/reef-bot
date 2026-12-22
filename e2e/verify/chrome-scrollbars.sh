#!/usr/bin/env bash
# The browser with its scrollbars: headless runs hide them, and a white one went unseen that way.
args=()
for a in "$@"; do [ "$a" = --hide-scrollbars ] || args+=("$a"); done
exec "$CHROME_REAL" "${args[@]}"
