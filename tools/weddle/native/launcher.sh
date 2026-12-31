#!/bin/sh
# Transform a stock Show launcher on stdin. Refuse already patched or unknown launchers.
set -eu
case ${1-} in crown|checkers) ;; *) exit 2 ;; esac
awk -v board="$1" '
/TECHO5_EXCLUSIVE_ASP/ { exit 1 }
/^echo "techo5-run: starting / {
    count++
    print "cd / || exit 1"
    print "mkdir -p /run/techo5/voice || exit 1"
    print "export TECHO5_EXCLUSIVE_ASP=" board " TECHO5_EXCLUSIVE_ASP_STRICT=" board
    print "export TECHO5_ENE_DIR=/usr/share/techo5/owner-ene"
    print "if [ -d \"$TECHO5_ENE_DIR\" ]; then export TECHO5_ENE_STOP_MODE=native; fi"
}
{ print }
END { if (count != 1) exit 1 }
'
