#!/bin/bash
# SPDX-FileCopyrightText: 2026 Coffey Labs LLC
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# inbuxa upgrade, the webmail on the host, when only its Node has moved: an
# older installer put an older Node 26 in /opt/inbuxa/node, and this one
# swaps the pinned one in and restarts the webmail on it, though the
# webmail's own release is not due. OLD_REF must pin an older Node than this
# tree and, to test the restart on its own, the same webmail release.
#
# An older installer left that Node owned by whatever user ID its tarball
# records (1000 or 1001, by release and architecture), so this one must
# replace it without ever running it as root:
# a wrapper put in its place leaves a mark if it is.
#
#   OLD_REF=v27.1-rc.34 e2e/vm/run.sh e2e/cases/upgrade-node-host.sh
set -uo pipefail

pass=0; fail=0
ok()   { echo "  ok   $*"; pass=$((pass+1)); }
bad()  { echo "  FAIL $*"; fail=$((fail+1)); }
NODE=/opt/inbuxa/node/bin/node
UNIT=inbuxa-webmail.service

echo "==> installed by the older installer"
OUT="$(/tmp/inbuxa-old install --local --domain example.test --webmail host --install-deps --yes 2>&1)"; rc=$?
[ $rc -eq 0 ] && ok "installed (exit 0)" || { bad "install exit $rc"; echo "$OUT" | tail -8 | sed 's/^/    /'; }
OLDN=$($NODE --version)
OLDPID=$(systemctl show -p MainPID --value $UNIT)
echo "    webmail on Node $OLDN (pid $OLDPID)"
MARK=/root/old-node-ran-as-root
rm -f $MARK
OWNER=$(stat -c %u:%g $NODE)
[ "${OWNER%%:*}" != 0 ] && ok "the old installer left bin/node to user ID ${OWNER%%:*}" || bad "bin/node is root's: OLD_REF has the fix"
mv $NODE $NODE-real
printf '#!/bin/sh\n[ "$(id -u)" = 0 ] && touch %s\nexec "$0-real" "$@"\n' $MARK > $NODE
chmod 755 $NODE; chown $OWNER $NODE
FROM="not run \($NODE belongs to user ID ${OWNER%%:*}, not root\)"

echo
echo "==> what upgrade says"
CHECK="$(/tmp/inbuxa upgrade --check 2>&1)"; rc=$?
[ $rc -eq 10 ] && ok "--check exits 10" || bad "--check exit $rc"
grep -q "Node can be upgraded" <<<"$CHECK" && ok "and says the Node can be upgraded" || { bad "--check doesn't mention Node"; echo "$CHECK" | sed 's/^/    /'; }
DRY="$(/tmp/inbuxa upgrade --dry-run 2>&1)"
grep -qE "^  node +host +$FROM -> 26\." <<<"$DRY" && ok "the dry run shows node $FROM -> the pin" || { bad "dry run"; echo "$DRY" | sed 's/^/    /'; }
grep -qE "^  webmail +host +already " <<<"$DRY" && ok "with the webmail's release not due" || bad "the webmail's release is due too: OLD_REF has another webmail pin"

echo
echo "==> upgrading"
OUT="$(/tmp/inbuxa upgrade --yes 2>&1)"; rc=$?
echo "$OUT" | grep -v '^    |' | tail -8 | sed 's/^/    /'
[ $rc -eq 0 ] && ok "upgraded (exit 0)" || bad "upgrade exit $rc"
NEWN=$($NODE --version)
[ "$NEWN" != "$OLDN" ] && ok "Node is $NEWN" || bad "Node is still $OLDN"
[ "$(stat -c %U:%G $NODE)" = root:root ] && ok "its files are root's" || bad "bin/node is $(stat -c %U:%G $NODE)'s"
[ -z "$(find /opt/inbuxa/node ! -user root -print -quit)" ] && ok "every one of them" || bad "some aren't: $(find /opt/inbuxa/node ! -user root | head -3)"
[ ! -e /opt/inbuxa/node.next ] && [ ! -e /opt/inbuxa/node.prev ] && ok "nothing left beside it" || bad "node.next or node.prev left behind"
[ ! -e $MARK ] && ok "the old Node was never run as root" || bad "the old Node ran as root"
PID=$(systemctl show -p MainPID --value $UNIT)
[ "$PID" != "$OLDPID" ] && ok "the webmail was restarted (pid $PID)" || bad "the webmail is the same process"
[ "$(readlink -f /proc/$PID/exe)" = $NODE ] && ok "on the new Node" || bad "it runs $(readlink /proc/$PID/exe)"
curl -fsS http://127.0.0.1:8080/api/health | grep -q '"ok":true' && ok "and answers healthy" || bad "no health on 8080"

echo
echo "==> upgrading again"
/tmp/inbuxa upgrade --check >/dev/null 2>&1; rc=$?
[ $rc -eq 0 ] && ok "--check exits 0: nothing left" || bad "--check exit $rc"

echo
echo "==> $pass passed, $fail failed"
[ "$fail" -eq 0 ]
