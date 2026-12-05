#!/bin/bash
# SPDX-FileCopyrightText: 2026 Coffey Labs LLC
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# inbuxa upgrade, server in a container, installed by an installer from
# before #122 that pins the same releases as this one: the only thing to do
# is give the server its open-file limit, and upgrade does that on its own.
#
# Run from the host with an OLD_REF that pins what this installer pins:
#   OLD_REF=v27.1-rc.22 e2e/vm/run.sh e2e/cases/upgrade-server-limit.sh
set -uo pipefail

pass=0; fail=0
ok()   { echo "  ok   $*"; pass=$((pass+1)); }
bad()  { echo "  FAIL $*"; fail=$((fail+1)); }
DIR=/var/lib/inbuxa
rt() { command -v docker >/dev/null 2>&1 && echo docker || echo podman; }
img() { grep -o "inbuxa-$1:[^ ]*" $DIR/compose.yaml; }
nofile() {
  local pid
  pid=$($(rt) inspect -f '{{.State.Pid}}' "$($(rt) compose -f $DIR/compose.yaml ps -q server)") || return 1
  awk '/^Max open files/ {print $4, $5}' /proc/$pid/limits
}
signs_in() {
  local user pass
  user=$(awk '/^first mailbox/ {print $3}' "$DIR/credentials.txt")
  pass=$(awk '/^first mailbox/{getline; print $2}' "$DIR/credentials.txt")
  curl -s -X POST http://127.0.0.1:8081/api/auth -H 'Content-Type: application/json' -H 'Accept: application/json' \
    -d "{\"type\":\"authCode\",\"accountName\":\"$user\",\"accountSecret\":\"$pass\",\"clientId\":\"ihasmail-inbuxa\",\"redirectUri\":\"http://127.0.0.1:8080/api/auth/callback\",\"codeChallenge\":\"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM\",\"codeChallengeMethod\":\"S256\"}" \
    | grep -q '"client_\{0,1\}[cC]ode"'
}

echo "==> installed by the older installer"
OUT="$(/tmp/inbuxa-old install --local --domain example.test --install-deps --yes 2>&1)"; rc=$?
[ $rc -eq 0 ] && ok "installed with $(/tmp/inbuxa-old version)" || { bad "old install exit $rc"; echo "$OUT" | tail -8 | sed 's/^/    /'; }
grep -q 'nofile:' $DIR/compose.yaml && bad "the older installer already sets the limit; pick an OLD_REF from before #122" || ok "its compose file sets no limit"
echo "    open files before: $(nofile)"
BEFORE="$(img server) $(img admin) $(img webmail)"

echo
echo "==> what this installer says about it"
CHECK="$(/tmp/inbuxa upgrade --check 2>&1)"; rc=$?
[ $rc -eq 10 ] && grep -q "open-file limit" <<<"$CHECK" && ok "upgrade --check: something to do (exit 10)" || { bad "check exit $rc"; echo "$CHECK" | sed 's/^/    /'; }
DRY="$(/tmp/inbuxa upgrade --dry-run 2>&1)"; rc=$?
[ $rc -eq 0 ] && grep -q "65536 open files" <<<"$DRY" && ok "upgrade --dry-run names the limit" || { bad "dry run exit $rc"; echo "$DRY" | sed 's/^/    /'; }
grep -q -- ' -> ' <<<"$DRY" && bad "the dry run moves a release" || ok "and moves no release"
grep -q 'nofile:' $DIR/compose.yaml && bad "a dry run changed the compose file" || ok "a dry run changed nothing"

echo
echo "==> upgrading"
OUT="$(/tmp/inbuxa upgrade --yes 2>&1)"; rc=$?
echo "$OUT" | tail -8 | sed 's/^/    /'
[ $rc -eq 0 ] && ok "upgraded (exit 0)" || bad "upgrade exit $rc"
[ "$(grep -c 'nofile:' $DIR/compose.yaml)" = 1 ] && ok "the compose file sets the limit once" || bad "the compose file has $(grep -c 'nofile:' $DIR/compose.yaml) nofile lines"
[ "$(nofile)" = "65536 65536" ] && ok "the server has 65536 open files" || bad "the server's open-file limit is $(nofile)"
[ "$BEFORE" = "$(img server) $(img admin) $(img webmail)" ] && ok "the images are unchanged" || bad "the images changed"
ls $DIR/backups/server-*.tar.gz >/dev/null 2>&1 && bad "it archived the data for a restart" || ok "no archive for a restart with the same release"
STATE="$($(rt) compose -f $DIR/compose.yaml ps --format '{{.Service}} {{.State}}')"
for s in server console webmail; do grep -q "^$s running" <<<"$STATE" && ok "$s is running" || bad "$s is not running"; done
signs_in && ok "the same mailbox still signs in" || bad "the first mailbox no longer signs in"

echo
echo "==> again"
OUT="$(/tmp/inbuxa upgrade --yes 2>&1)"; rc=$?
[ $rc -eq 0 ] && grep -q "Nothing to do" <<<"$OUT" && ok "a second upgrade has nothing to do" || { bad "second upgrade: exit $rc"; echo "$OUT" | sed 's/^/    /'; }
/tmp/inbuxa upgrade --check >/dev/null 2>&1; rc=$?
[ $rc -eq 0 ] && ok "upgrade --check: nothing to do (exit 0)" || bad "check exit $rc"

echo
echo "==> $pass passed, $fail failed"
[ "$fail" -eq 0 ]
