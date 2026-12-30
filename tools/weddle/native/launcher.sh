#!/bin/sh
# Transform a stock Show launcher on stdin. Refuse already patched or unknown launchers.
set -eu
case ${1-} in crown|checkers) ;; *) exit 2 ;; esac
awk -v board="$1" '
/TECHO5_EXCLUSIVE_ASP/ { exit 1 }
$0 == "mkdir -p /run/techo5 && : > /run/techo5/run-started" {
    count++
    print "mkdir -p /run/techo5/voice || exit 1"
    print "export TECHO5_EXCLUSIVE_ASP=" board " TECHO5_EXCLUSIVE_ASP_STRICT=" board
}
{ print }
END { if (count != 1) exit 1 }
'
