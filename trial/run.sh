set -eu
export RT=$(mktemp -d); mkdir $RT/bin; echo "script bash: $(/bin/bash --version | head -1)"
cat > $RT/bin/gh <<'G'
#!/bin/bash
echo "gh $*" >>$RT/log
case "$*" in
"api user"*) echo 67861031;; *PUT*) cat >/dev/null;; *POST*) echo main >>$RT/st;; *policies*) cat $RT/st 2>/dev/null;;
"api repos"*) echo bhanuprakaash;; "secret set"*) echo "  got $(shasum | cut -c1-12)" >>$RT/log;; "secret list --env"*) echo NAMES;;
esac
exit 0
G
chmod +x $RT/bin/gh; export PATH=$RT/bin:$PATH REEF_DIR=$PWD KEY_FILE=$RT/key
pw='p"a s$s\w'"'"'é1'
(cd desktop && CI=true bunx tauri signer generate -w $RT/key -p "$pw" >/dev/null 2>&1)
t() { echo "=== $1"; : >$RT/log; /bin/bash trial/setup.sh || echo "exit $?"; grep -A1 'secret set' $RT/log || true; }
echo "$pw" | t "a key Reef does not trust"
sed -i '' "s|\"pubkey\": \".*\"|\"pubkey\": \"$(cat $RT/key.pub)\"|" desktop/src-tauri/tauri.conf.json
echo "expected key $(printf %s "$(cat $RT/key)" | shasum | cut -c1-12) password $(printf %s "$pw" | shasum | cut -c1-12)"
printf 'wrong\n%s\n' "$pw" | t "wrong password, then right"
rm $RT/key; t "again, key file gone, nothing typed" </dev/null
security delete-generic-password -s "Reef signing" -a password >/dev/null 2>&1
t "no password available" </dev/null
security delete-generic-password -s "Reef signing" -a key >/dev/null 2>&1; t "no key anywhere" </dev/null
(cd desktop && CI=true bunx tauri signer generate -w $RT/key >/dev/null 2>&1) || echo "generate failed"
sed -i '' "s|\"pubkey\": \".*\"|\"pubkey\": \"$(cat $RT/key.pub)\"|" desktop/src-tauri/tauri.conf.json
grep -c . $RT/key; t "a key without a password" </dev/null
security delete-generic-password -s "Reef signing" -a key >/dev/null 2>&1
rm -f $RT/key; pw='plain pass 0x12"'; (cd desktop && CI=true bunx tauri signer generate -w $RT/key -p "$pw" >/dev/null 2>&1)
sed -i '' "s|\"pubkey\": \".*\"|\"pubkey\": \"$(cat $RT/key.pub)\"|" desktop/src-tauri/tauri.conf.json
echo "expected key $(printf %s "$(cat $RT/key)" | shasum | cut -c1-12) password $(printf %s "$pw" | shasum | cut -c1-12)"
echo "$pw" | t "a plain password"; rm $RT/key; t "again, nothing typed" </dev/null
