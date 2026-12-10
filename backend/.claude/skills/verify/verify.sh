#!/usr/bin/env bash
# Real-model check of reefd on a temp home: a reply lands whole, history survives a restart, Stop
# works and leaves no process. Prints VERIFY OK or VERIFY FAILED: <step>.
set -euo pipefail
root=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
engine="$root/engine/dist/reef-engine"
[ -x "$engine" ] || { echo "VERIFY FAILED: no $engine (make engine/dist/reef-engine)"; exit 1; }
claude=$(command -v claude) || { echo "VERIFY FAILED: claude is not on PATH"; exit 1; }

T=$(mktemp -d)
home="$T/home"
bin="$T/bin" # the engine and claude run through links here, so their command lines name this run
mkdir -p "$bin"
ln -s "$engine" "$bin/reef-engine"
ln -s "$claude" "$bin/claude"
reefd="$T/reefd"
(cd "$root/backend" && go build -o "$reefd" ./cmd/reefd)
token=$(openssl rand -hex 16)
pids=()

cleanup() {
	exec 3>&- 2>/dev/null || true
	for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done
	sleep 1
	pkill -9 -f "$T" 2>/dev/null || true
	rm -rf "$T"
}
trap cleanup EXIT
fail() {
	echo "VERIFY FAILED: $*"
	echo "--- reefd log tail"
	tail -n 20 "$home/logs/reefd.log" 2>/dev/null || true
	exit 1
}

# until_ SECONDS CMD...: polls CMD every 0.2 s.
until_() {
	local end=$((SECONDS + $1))
	shift
	until "$@"; do
		[ $SECONDS -lt $end ] || return 1
		sleep 0.2
	done
}

start() {
	rm -f "$T/in" "$T/out"
	mkfifo "$T/in"
	PATH="$bin:$PATH" REEF_TOKEN=$token REEF_ENGINE="$bin/reef-engine" \
		"$reefd" --home "$home" <"$T/in" >"$T/out" 2>>"$T/err" &
	pids+=($!)
	exec 3>"$T/in"
	until_ 10 grep -q ready "$T/out" || fail "reefd never printed its ready line"
	port=$(jq -r .port "$T/out")
	url="http://127.0.0.1:$port"
	curl -sf -c "$T/jar" -o /dev/null "$url/?token=$token" || true
	bot=$(curl -sf -b "$T/jar" "$url/api/bots" | jq -r '.[0].id')
	curl -sN -b "$T/jar" "$url/api/bots/$bot/stream" >"$T/stream" 3>&- &
	pids+=($!)
}
quit() {
	exec 3>&-
	until_ 15 reefd_gone || fail "reefd did not exit when stdin closed"
}
snapshot() { awk '/^event: snapshot/{getline; s=$0} END{print substr(s, 7)}' "$T/stream"; }
committed() { snapshot | jq -e '.running == null and (.messages | length) == 2' >/dev/null; }
ended() { snapshot | jq -e '.running == null' >/dev/null; }
# working: a run is open and its engine and claude are up.
working() {
	snapshot | jq -e '.running != null' >/dev/null && [ "$(pgrep -f "$bin" | wc -l | tr -d ' ')" -ge 2 ]
}
has_snapshot() { grep -q '^event: snapshot' "$T/stream"; }
reefd_gone() { ! pgrep -f "$reefd" >/dev/null; }
send() {
	curl -sf -b "$T/jar" -H 'Content-Type: application/json' \
		-d "$(jq -nc --arg id "$1" --arg text "$2" '{id:$id,text:$text}')" "$url/api/bots/$bot/messages"
}

# The seeded bot is Sonnet; this check uses Haiku. Open the home once, then change its model.
start
quit
sqlite3 "$home/reef.db" "UPDATE bots SET model = 'haiku', effort = ''"
echo "home $home, bot model set to haiku"

echo "1. the reply lands whole"
start
send m1 "Reply with exactly three short sentences about the sea."
until_ 90 committed ||
	fail "1: no committed reply in 90 s"
others=$(grep '^event: ' "$T/stream" | grep -vc '^event: snapshot$' || true)
reply=$(snapshot | jq -r '.messages[1].text')
status=$(snapshot | jq -r '.messages[0].status')
echo "   frames other than snapshots: $others; message status: $status; reply: $reply"
[ "$others" = 0 ] && [ "$status" = done ] && [ -n "$reply" ] || fail "1: want only snapshots, done and a reply"

echo "2. history survives a restart"
quit
start
until_ 10 has_snapshot || fail "2: no snapshot after restart"
after=$(snapshot | jq -c '[.messages[] | {from, text, status}]')
echo "   first snapshot after restart: $after"
[ "$(snapshot | jq -r '.messages[1].text')" = "$reply" ] || fail "2: history lost"

echo "3. Stop works"
send m2 "Write a 600-word story about a lighthouse keeper. No preamble."
until_ 60 working ||
	fail "3: found no engine and claude while the run works, so the check after Stop proves nothing"
run=$(snapshot | jq -r '.running.runId')
during=$(pgrep -f "$bin" | wc -l | tr -d ' ')
echo "   run $run working; processes under $bin: $during"
stopped_at=$SECONDS
curl -sf -b "$T/jar" -H 'Content-Type: application/json' -d "{\"runId\":$run}" "$url/api/bots/$bot/stop"
until_ 15 ended ||
	fail "3: the run did not end after Stop"
echo "   ended $((SECONDS - stopped_at)) s after Stop; message: $(snapshot | jq -c '.messages[2] | {status, error}'); messages: $(snapshot | jq '.messages | length')"
[ "$(snapshot | jq -r '.messages[2].status + " " + .messages[2].error')" = "failed stopped" ] || fail "3: want failed stopped"
[ "$(snapshot | jq '.messages | length')" = 3 ] || fail "3: a reply was kept"
left=$(pgrep -fl "$bin" || true)
echo "   processes under $bin after Stop: ${left:-none}"
[ -z "$left" ] || fail "3: processes left after Stop"

quit
echo "VERIFY OK"
