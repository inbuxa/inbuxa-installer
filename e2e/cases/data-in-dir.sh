#!/bin/bash
# SPDX-FileCopyrightText: 2026 Coffey Labs LLC
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# #120: a server in a container keeps its data under --dir. An install from
# before kept it in the runtime's named volumes; running the new installer
# keeps it there, and --data-in-dir moves it into DIR/volumes, keeping the
# volumes, with the same mailbox signing in afterwards.
#
# Run from the host with an installer from before #120:
#   OLD_REF=v2026.12.12 e2e/vm/run.sh e2e/cases/data-in-dir.sh
set -uo pipefail

pass=0; fail=0
ok()   { echo "  ok   $*"; pass=$((pass+1)); }
bad()  { echo "  FAIL $*"; fail=$((fail+1)); }
DIR=/var/lib/inbuxa
[ -x /tmp/inbuxa-old ] || { echo "needs OLD_REF: an installer before #120"; exit 1; }
rt() { command -v docker >/dev/null 2>&1 && echo docker || echo podman; }
signs_in() {
  local user pass
  user=$(awk '/^first mailbox/ {print $3}' "$DIR/credentials.txt")
  pass=$(awk '/^first mailbox/{getline; print $2}' "$DIR/credentials.txt")
  curl -s -X POST http://127.0.0.1:8081/api/auth -H 'Content-Type: application/json' -H 'Accept: application/json' \
    -d "{\"type\":\"authCode\",\"accountName\":\"$user\",\"accountSecret\":\"$pass\",\"clientId\":\"ihasmail-inbuxa\",\"redirectUri\":\"http://127.0.0.1:8080/api/auth/callback\",\"codeChallenge\":\"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM\",\"codeChallengeMethod\":\"S256\"}" \
    | grep -q '"client_\{0,1\}[cC]ode"'
}
server_mount() { $(rt) inspect -f '{{range .Mounts}}{{if eq .Destination "/var/lib/inbuxa"}}{{.Type}} {{.Source}}{{.Name}}{{end}}{{end}}' "$($(rt) ps -aq --filter label=com.docker.compose.project=inbuxa --filter label=com.docker.compose.service=server | head -1)" 2>/dev/null; }

echo "==> installed by an installer from before #120"
OUT="$(/tmp/inbuxa-old install --local --domain example.test --install-deps --yes 2>&1)"; rc=$?
[ $rc -eq 0 ] && ok "installed with $(/tmp/inbuxa-old version)" || { bad "old install exit $rc"; echo "$OUT" | tail -8 | sed 's/^/    /'; }
for _ in $(seq 1 30); do signs_in && break; sleep 2; done
signs_in && ok "the first mailbox signs in" || bad "no sign-in to start with"
grep -q "^volume" <<<"$(server_mount)" && ok "its data is in a named volume: $(server_mount)" || bad "the old install's data: $(server_mount)"

echo
echo "==> the new installer keeps it there"
OUT="$(/tmp/inbuxa install --local --domain example.test --yes 2>&1)"; rc=$?
[ $rc -eq 0 ] && ok "converged (exit 0)" || { bad "exit $rc"; grep -E "stopped:|problem:|cannot" <<<"$OUT" | sed 's/^/    /'; }
grep -q -- "--data-in-dir moves" <<<"$OUT" && ok "it says --data-in-dir would move it" || bad "no word of --data-in-dir"
grep -q "^volume" <<<"$(server_mount)" && ok "still in its named volume" || bad "moved unasked: $(server_mount)"
[ ! -e $DIR/volumes ] && ok "nothing in $DIR/volumes" || bad "$DIR/volumes was made: $(ls -A $DIR/volumes)"
OUT="$(/tmp/inbuxa install --local --domain example.test --data-in-dir --dry-run 2>&1)"
grep -q "stopped while they are" <<<"$OUT" && ok "a dry run says what --data-in-dir does" || bad "dry run: $(echo "$OUT" | tail -4)"
[ ! -e $DIR/volumes ] && ok "and does nothing" || bad "a dry run made $DIR/volumes"

echo
echo "==> --data-in-dir moves it"
OUT="$(/tmp/inbuxa install --local --domain example.test --data-in-dir --yes 2>&1)"; rc=$?
echo "$OUT" | grep -A2 "moving the mail server's" | sed 's/^/    /'
[ $rc -eq 0 ] && ok "moved (exit 0)" || { bad "exit $rc"; echo "$OUT" | tail -12 | sed 's/^/    /'; }
[ "$(server_mount)" = "bind $DIR/volumes/inbuxa-data" ] && ok "the server's data is $DIR/volumes/inbuxa-data" || bad "the server's data: $(server_mount)"
[ -s $DIR/volumes/inbuxa-etc/config.json ] && ok "its configuration came along" || bad "no config.json in $DIR/volumes/inbuxa-etc"
[ "$(stat -c %u:%g $DIR/volumes/inbuxa-data)" = 2000:2000 ] && ok "owned by the image's user" || bad "owned by $(stat -c %u:%g $DIR/volumes/inbuxa-data)"
for _ in $(seq 1 30); do signs_in && break; sleep 2; done
signs_in && ok "the same mailbox signs in: the data came along" || bad "the first mailbox no longer signs in"
$(rt) volume inspect inbuxa_inbuxa-data >/dev/null 2>&1 && ok "the named volumes are kept" || bad "the named volumes are gone"
grep -q '"dataInDir": true' /etc/inbuxa/install.json && ok "the install record says so" || bad "the install record doesn't say dataInDir"

echo
echo "==> and once is enough"
OUT="$(/tmp/inbuxa install --local --domain example.test --data-in-dir --yes 2>&1)"; rc=$?
[ $rc -eq 0 ] && ! grep -q "moving the mail server's" <<<"$OUT" && ok "again is a converge, not another move" || { bad "exit $rc"; grep -E "stopped:|problem:|cannot" <<<"$OUT" | sed 's/^/    /'; }
signs_in && ok "the mailbox still signs in" || bad "sign-in after a second run"
OUT="$(/tmp/inbuxa backup --yes 2>&1)"; rc=$?
NAME=$(ls -t $DIR/backups/server-*.tar.gz 2>/dev/null | head -1)
LIST="$(tar -tzf "$NAME" 2>/dev/null)" # not piped into grep -q: pipefail would see tar's SIGPIPE
[ $rc -eq 0 ] && grep -q '^\./etc/config.json$' <<<"$LIST" && ok "a backup archives $DIR/volumes: $(basename "$NAME")" || { bad "backup exit $rc, $NAME"; head -5 <<<"$LIST" | sed 's/^/    /'; }

echo
echo "==> $pass passed, $fail failed"
[ $fail -eq 0 ]
