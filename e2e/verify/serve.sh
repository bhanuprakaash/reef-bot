#!/usr/bin/env bash
# The app under test on a fixed port, from a fresh home: the real reefd and web app, a scripted model
# and a fake Slack (backend/e2e/verify_serve_test.go). Usage: serve.sh start|stop|restart [full|firstrun]
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
seed=${2:-full} port=${VERIFY_PORT:-7801} dir=$root/.test-results/verify
mkdir -p "$dir"
pid=$dir/serve-$port.pid log=$dir/serve-$port.log
stop() {
	[ -f "$pid" ] || return 0
	kill -TERM "$(cat "$pid")" 2>/dev/null || true
	for _ in $(seq 60); do kill -0 "$(cat "$pid")" 2>/dev/null || break; sleep 0.25; done
	rm -f "$pid"
}
start() {
	make -s -C "$root" ui engine/dist/reef-engine >/dev/null
	(cd "$root/backend" && go test -c -tags ui,verify -o "$dir/serve.test" ./e2e)
	cd "$root/backend/e2e"
	VERIFY_SEED=$seed VERIFY_PORT=$port nohup "$dir/serve.test" -test.run '^TestVerifyServe$' -test.timeout 0 -test.v >"$log" 2>&1 </dev/null &
	echo $! >"$pid"
	for _ in $(seq 120); do
		grep 'VERIFY READY' "$log" && return
		kill -0 "$(cat "$pid")" 2>/dev/null || break
		sleep 0.25
	done
	tail -30 "$log"
	exit 1
}
case $1 in start) start ;; stop) stop ;; restart) stop && start ;; esac
