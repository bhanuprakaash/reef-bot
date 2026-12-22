#!/usr/bin/env bash
# Every deterministic check, each half from a fresh server. Rows go to .test-results/verify/run/rows.jsonl.
# Usage: run.sh            all of it
#        run.sh <grep>     the tests whose title matches, on the full data
set -uo pipefail
cd "$(dirname "$0")"
export VERIFY_OUT=$PWD/../../.test-results/verify/run
rm -rf "$VERIFY_OUT" && mkdir -p "$VERIFY_OUT"
play() { ../node_modules/.bin/playwright test -c playwright.config.ts "$@"; }
trap './serve.sh stop' EXIT
./serve.sh restart full || exit 1
if [ $# -gt 0 ]; then
	play --grep "$1"
	exit
fi
play 1-parity 2-flows
s=$?
./serve.sh restart full && play 4-regressions || s=1
./serve.sh restart firstrun && play 3-firstrun || s=1
exit $s
