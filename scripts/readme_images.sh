#!/usr/bin/env bash
# makes docs/img/panel-zap.png and docs/img/impact-cobra.gif from real runs, needs go node 22+ ffmpeg chrome and the study store in .cache
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
chrome="${CHROME:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}" # CHROME=... for another chrome
port="${CDP_PORT:-9333}"
page="https://pkg.go.dev/go.uber.org/zap@v1.15.0/zapcore" # the zap pair checked by hand in how it works section 14
dep="github.com/spf13/pflag" # the cobra v1.9.1 break from the warnings run
to="v1.0.8"
tmp="$(mktemp -d)"
pids=()
cleanup() {
  for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done # server and chrome
  wait 2>/dev/null || true
  chmod -R u+w "$tmp" 2>/dev/null || true # module cache files are read only
  rm -rf "$tmp"
}
trap cleanup EXIT
mkdir -p "$tmp/shots" "$tmp/session" "$tmp/frames" docs/img

go build -o bin/semver-drift ./cmd/semver-drift
if curl -s -o /dev/null http://127.0.0.1:7070/api/v1/health; then
  echo "something already listens on 127.0.0.1:7070, stop it first" >&2
  exit 1
fi
./bin/semver-drift serve -cache .cache >"$tmp/serve.log" 2>&1 &
pids+=($!)

"$chrome" --headless=new --user-data-dir="$tmp/profile" --remote-debugging-port="$port" \
  --enable-unsafe-extension-debugging --no-first-run --no-default-browser-check --window-size=1440,900 \
  about:blank >"$tmp/chrome.log" 2>&1 &
pids+=($!)
for _ in $(seq 50); do
  curl -s -o /dev/null "http://127.0.0.1:$port/json/version" && curl -s -o /dev/null http://127.0.0.1:7070/api/v1/health && break
  sleep 0.2
done

# 1 the real side panel next to the pkg.go.dev page, glued with a 1px border like chrome draws
node scripts/capture/panel.mjs "$port" "$root/extension" "$page" "$tmp/shots"
ffmpeg -loglevel error -y -i "$tmp/shots/page.png" -i "$tmp/shots/panel.png" \
  -filter_complex "[1]pad=iw+1:ih:1:0:color=0xc4c7c5[p];[0][p]hstack" docs/img/panel-zap.png
echo "wrote docs/img/panel-zap.png"

# 2 impact on a copy of cobra v1.9.1, then the real upgrade and go build, every output recorded as it ran
export GOMODCACHE="$root/.cache/gomod" GOCACHE="$root/.cache/gobuild"
export CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-mod=mod GOWORK=off GOOS=linux GOARCH=amd64 # same env as cmd/warnings
src="$(cd "$tmp" && go mod download -json github.com/spf13/cobra@v1.9.1 | sed -n 's/^[[:space:]]*"Dir": "\(.*\)",$/\1/p')"
cp -R "$src" "$tmp/cobra"
chmod -R u+w "$tmp/cobra"
ln -s "$root/.cache" "$tmp/cache" # so the command on screen is short and still the one that ran
mkdir -p "$tmp/bin" && cp bin/semver-drift "$tmp/bin/"
n=0
record() {
  n=$((n + 1))
  echo "$1" >"$tmp/session/$n.cmd"
  (cd "$tmp/cobra" && PATH="$tmp/bin:$PATH" bash -c "$1" >"$tmp/session/$n.out" 2>&1) || true # the breaks exit 1 on purpose
  sed -i.bak "s#$tmp/cobra#.#g" "$tmp/session/$n.out" && rm "$tmp/session/$n.out.bak"
  cat "$tmp/session/$n.out"
}
record "go build ./... && echo build ok"
record "semver-drift impact -cache ../cache $dep@$to ."
record "go get $dep@$to"
record "go build ./..."
node scripts/capture/terminal.mjs "$port" "$tmp/session" "$tmp/frames" "cobra@v1.9.1 \$ "
(cd "$tmp/frames" && ffmpeg -loglevel error -y -f concat -i frames.txt \
  -vf "split[a][b];[a]palettegen=max_colors=32:stats_mode=full[p];[b][p]paletteuse=dither=none" \
  -loop 0 "$root/docs/img/impact-cobra.gif")
echo "wrote docs/img/impact-cobra.gif"
