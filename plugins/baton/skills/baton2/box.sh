#!/bin/bash
set -eu
umask 077
here=$(cd "$(dirname "$0")" && pwd)
root=${BATON2_HOME:-$HOME/.baton2}
mkdir -p "$root"; cd "$root"
ts=$(command -v tailscale || echo /Applications/Tailscale.app/Contents/MacOS/Tailscale)
case $(uname -sm) in
 'Darwin arm64') os=darwin-arm64;; 'Darwin x86_64') os=darwin-amd64;; 'Linux x86_64') os=linux-amd64;; *) exit 2;; esac
asset=baton2-box-$os
check(){ [[ $(shasum -a 256 "$1" | cut -d' ' -f1) = $(awk -v a="$asset" '$2==a{print $1}' "$here/SHA256SUMS") ]]; }
stop(){
 if [[ -f pid ]]; then p=$(cat pid); if [[ $p =~ ^[0-9]+$ ]] && ps -p "$p" -o command= | grep -q '^./baton2-box 8787$'; then kill "$p"; elif kill -0 "$p" 2>/dev/null; then echo 'PID 확인 필요';return 1; fi; rm -f pid urls; fi
}
case ${1:-} in
start)
 [[ ! -f pid ]] || { echo '기존 연결 확인 필요';exit 1; }
 "$ts" funnel status 2>&1 | grep -qi 'no serve config' || { echo '기존 설정 또는 Tailscale 상태 확인 필요';exit 1; }
 if ! check ./baton2-box 2>/dev/null; then
 curl -fLsS "https://github.com/netwaif/baton/releases/download/v0.3.0/$asset" -o box.tmp
 check box.tmp || { echo 'SHA256 불일치';exit 1; };chmod 700 box.tmp;mv box.tmp baton2-box;fi
 nohup ./baton2-box 8787 >urls 2>>events </dev/null & echo $! >pid
 sleep 1; kill -0 "$(cat pid)" || { stop;exit 1; }
 trap '"$ts" funnel --https=443 off || :; stop' EXIT
 "$ts" funnel --bg 8787
 status=$("$ts" funnel status 2>&1); echo "$status"; echo "$status" | grep -q 'Funnel on'; host=$(echo "$status" | grep -Eo 'https://[a-zA-Z0-9.-]+\.ts\.net' | head -1);test -n "$host"
 sed "s|http://127.0.0.1:8787|$host|g" urls
 trap - EXIT;;
task) check ./baton2-box; ./baton2-box task;;
end) [[ -f pid ]] || { echo '이 상자의 PID 없음. Funnel 상태 확인 필요';exit 1; }; rc=0; "$ts" funnel --https=443 off || rc=1; stop; "$ts" funnel status;exit "$rc";;
*) exit 2;; esac
