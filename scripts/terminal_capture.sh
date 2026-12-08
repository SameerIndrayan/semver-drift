#!/usr/bin/env bash
# Renders real output of a semver-drift command to a PNG with headless
# Chrome, for the README. Usage:
#   scripts/terminal_capture.sh docs/img/diff-testify.png -- ./bin/semver-drift diff github.com/stretchr/testify v1.11.1 v1.12.0
set -euo pipefail
out="$1"; shift; [ "$1" = "--" ] && shift
chrome="${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
{
  echo '<!doctype html><meta charset="utf-8"><style>body{margin:0;background:#1e1e1e}pre{color:#ddd;font:13px/1.45 Menlo,monospace;padding:16px;margin:0;white-space:pre}b{color:#8fd18f}</style><pre>'
  printf '<b>$ %s</b>\n' "$(printf '%s ' "$@" | sed 's/&/\&amp;/g; s/</\&lt;/g')"
  ("$@" 2>&1 || true) | sed 's/&/\&amp;/g; s/</\&lt;/g; s/>/\&gt;/g'
  echo '</pre>'
} > "$tmp/out.html"
lines=$(wc -l < "$tmp/out.html")
"$chrome" --headless=new --disable-gpu --hide-scrollbars --window-size=1180,$((lines * 19 + 30)) \
  --screenshot="$PWD/$out" "file://$tmp/out.html" >/dev/null 2>&1
echo "wrote $out"
