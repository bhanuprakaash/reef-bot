#!/usr/bin/env bash
# One Bombadil run (https://github.com/antithesishq/bombadil, 0.9.0) from a fresh server.
# Usage: bombadil.sh <spec name in bombadil/> [bombadil options]
#        bombadil.sh <spec name> --reproduce <trace file>
# BOMBADIL is the executable; CHROME the browser, Playwright's own Chromium by default.
set -euo pipefail
cd "$(dirname "$0")"
spec=$1
shift
out=$PWD/../../.test-results/verify/bombadil
mkdir -p "$out"
if [ -z "${CHROME:-}" ]; then
	CHROME=$(node -e 'process.stdout.write(require("@playwright/test").chromium.executablePath())')
fi
export CHROME_REAL=$CHROME CHROME=$PWD/chrome-scrollbars.sh
export VERIFY_PORT=${VERIFY_PORT:-7801}
trap './serve.sh stop' EXIT
./serve.sh restart full
# Chromium has no sandbox for root, as in a container.
[ "$(id -u)" != 0 ] || set -- --no-sandbox "$@"
"${BOMBADIL:-bombadil}" browser test --headless --width 1280 --height 860 --cookie reef_session=reef-verify \
	--output-path "$out/$spec-$(date +%H%M%S).bin" "$@" "http://127.0.0.1:$VERIFY_PORT/" "bombadil/$spec.ts"
