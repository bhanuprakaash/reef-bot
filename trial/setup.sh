#!/usr/bin/env bash
# Run on the Mac: bash ~/Downloads/set-up-release-key.sh
# Checks the update signing key and its password, saves both in the Mac's keychain, and puts them in
# GitHub's "release" environment (main only, you approve). Never prints either. Safe to run again:
# then it reads them from the keychain and asks nothing.
set -euo pipefail
repo=bhanuprakaash/reef-bot
file=${KEY_FILE:-$HOME/.tauri/reef-bot.key}
stop() { echo "STOP: $*"; exit 1; }
# -g, not -w: only -g marks a value it prints as hex, which it does for one with letters like é.
saved() {
	local v
	v=$(security find-generic-password -s "Reef signing" -a "$1" -g 2>&1 >/dev/null | sed -n 's/^password: //p')
	case $v in
	0x*) v=${v#0x} && printf %s "${v%% *}" | xxd -r -p ;;
	\"*) v=${v#?} && printf %s "${v%?}" ;;
	*) return 1 ;;
	esac
}
# In hex through stdin, so the value is never in the list of running programs.
save() { printf 'add-generic-password -U -s "Reef signing" -a %s -X %s\n' "$1" "$(printf %s "$2" | xxd -p | tr -d '\n')" | security -i >/dev/null; }
key_id() { base64 -d | sed -n 2p | base64 -d | xxd -p -s 2 -l 8; }

command -v gh >/dev/null || stop "gh (GitHub's command line tool) is not installed"
me=$(gh api user --jq .id) || stop "gh is not signed in. Run: gh auth login"
[ "$me" = 67861031 ] || stop "gh is signed in to another GitHub account, not bhanuprakaash. Run: gh auth switch"
app=
for d in ${REEF_DIR:-"$HOME/personal/reef-release" "$HOME/personal/reef-bot-app"}; do
	if [ -x "$d/desktop/node_modules/.bin/tauri" ]; then app=$d/desktop; break; fi
done
[ -n "$app" ] || stop "no Reef folder with its packages installed. In ~/personal/reef-bot-app run: bun install"

if [ -s "$file" ]; then key=$(cat "$file"); else key=$(saved key) || stop "no signing key at $file or in the keychain"; fi

echo "1. Checking the key and its password by signing an empty test file"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
: >"$tmp/test"
signs() {
	(cd "$app" && CI=true TAURI_SIGNING_PRIVATE_KEY=$key TAURI_SIGNING_PRIVATE_KEY_PASSWORD=$password \
		bunx --no-install tauri signer sign "$tmp/test") >/dev/null 2>&1
}
password=$(saved password) || password=
while ! signs; do
	[ -z "$password" ] || echo "   The key doesn't open with that password. Try again."
	read -rsp "   Signing key password (hidden, Ctrl-C to stop): " password || stop "no password"
	echo
done
[ "$(key_id <"$tmp/test.sig")" = "$(sed -n 's/.*"pubkey": "\(.*\)".*/\1/p' "$app/src-tauri/tauri.conf.json" | key_id)" ] ||
	stop "this is not the key that installed Reef apps trust. Nothing was saved."

echo "2. Saving both in the keychain, as \"Reef signing\""
save key "$key"
[ -z "$password" ] || save password "$password"
[ "$(saved key)" = "$key" ] && [ "$(saved password || true)" = "$password" ] || stop "the keychain did not keep them. GitHub was not changed."

echo "3. Making the release environment on GitHub: main only, and you approve"
gh api -X PUT "repos/$repo/environments/release" --input - >/dev/null <<JSON
{"prevent_self_review": false,
 "reviewers": [{"type": "User", "id": $me}],
 "deployment_branch_policy": {"protected_branches": false, "custom_branch_policies": true}}
JSON
branches() { gh api "repos/$repo/environments/release/deployment-branch-policies" --jq '.branch_policies[].name'; }
if [ -z "$(branches)" ]; then
	gh api -X POST "repos/$repo/environments/release/deployment-branch-policies" -f name=main -f type=branch >/dev/null
fi
# The key goes in only once GitHub confirms both rules.
[ "$(branches)" = main ] || stop "the environment lets in more than main: $(branches | tr '\n' ' '). The key was not added to GitHub."
who=$(gh api "repos/$repo/environments/release" --jq '.protection_rules[] | select(.type == "required_reviewers") | .reviewers[].reviewer.login')
[ "$who" = bhanuprakaash ] || stop "you are not the only reviewer (${who:-none}). The key was not added to GitHub."

echo "4. Adding both to it"
printf %s "$key" | gh secret set TAURI_SIGNING_PRIVATE_KEY --env release --repo "$repo"
if [ -n "$password" ]; then
	printf %s "$password" | gh secret set TAURI_SIGNING_PRIVATE_KEY_PASSWORD --env release --repo "$repo"
fi

echo
echo "DONE. In the release environment:"
gh secret list --env release --repo "$repo"
others=$(gh secret list --repo "$repo")
if [ -n "$others" ]; then
	echo
	echo "CHECK: these are outside it, where any branch can read them. Delete any that hold the key or password:"
	echo "$others"
	echo "https://github.com/$repo/settings/secrets/actions"
fi
