#!/bin/sh
# Save an MCP server's initialize and tools/list responses for MCPstet.
# This script starts or contacts the server; MCPstet itself never does.
# See docs/EXPORT.md.
set -u

usage() {
  cat <<'EOF'
Save an MCP server's tool list and instructions for MCPstet.

Usage:
  export.sh [-o FILE] [-t SECONDS] -- COMMAND [ARGUMENT...]
      a server that runs as a local command
  export.sh [-o FILE] [-t SECONDS] [-H HEADER]... URL
      a server at an HTTP address

Options:
  -o FILE      where to save the export (default: export.json)
  -t SECONDS   how long to wait for the server (default: 30)
  -H HEADER    an HTTP header, such as -H "Authorization: Bearer $TOKEN".
               Repeat it for more headers.

The file holds exactly what the server sent. It is written only when the
server answered both requests.
EOF
}

fail() {
  printf 'export.sh: %s\n' "$*" >&2
  exit 1
}

out=export.json
timeout=30
tmp=$(mktemp -d 2>/dev/null) || fail "cannot create a temporary folder"
pid=
cleanup() {
  [ -n "$pid" ] && kill "$pid" 2>/dev/null
  rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT TERM
: > "$tmp/headers"

while [ $# -gt 0 ]; do
  case $1 in
    -h|--help) usage; exit 0 ;;
    -o) [ $# -ge 2 ] || fail "-o needs a file name"; out=$2; shift 2 ;;
    -t) [ $# -ge 2 ] || fail "-t needs a number of seconds"; timeout=$2; shift 2 ;;
    -H) [ $# -ge 2 ] || fail "-H needs a header"; printf '%s\n' "$2" >> "$tmp/headers"; shift 2 ;;
    --) shift; break ;;
    -*) fail "unknown option $1; run export.sh --help" ;;
    *) break ;;
  esac
done
case $timeout in
  ''|*[!0-9]*) fail "-t needs a whole number of seconds, not $timeout" ;;
esac
[ $# -gt 0 ] || { usage >&2; exit 2; }

version=2025-11-25
initialize='{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"'$version'","capabilities":{},"clientInfo":{"name":"mcpstet-export","version":"1"}}}'
initialized='{"jsonrpc":"2.0","method":"notifications/initialized"}'
list='{"jsonrpc":"2.0","id":2,"method":"tools/list"}'

# answered reports whether the server's output holds the response to id $1.
answered() {
  grep -q '^[[:space:]]*{.*"id"[[:space:]]*:[[:space:]]*'"$1"'[[:space:]]*[,}]' "$tmp/raw"
}

from_command() {
  : > "$tmp/raw"
  # The writer keeps the server's input open until both answers are in:
  # many servers stop as soon as their input ends.
  {
    printf '%s\n' "$initialize" "$initialized" "$list"
    while [ -d "$tmp" ] && [ ! -e "$tmp/done" ]; do sleep 0.2; done
  } | "$@" > "$tmp/raw" 2> "$tmp/stderr" &
  pid=$!

  deadline=$(( $(date +%s) + timeout ))
  status=
  while [ -z "$status" ]; do
    if answered 1 && answered 2; then
      status=ok
    elif ! kill -0 "$pid" 2>/dev/null; then
      status=exited
    elif [ "$(date +%s)" -ge "$deadline" ]; then
      status=timeout
    else
      sleep 0.2
    fi
  done
  : > "$tmp/done"
  # Give the server a moment to stop by itself.
  i=0
  while kill -0 "$pid" 2>/dev/null && [ $i -lt 10 ]; do sleep 0.2; i=$((i + 1)); done
  kill "$pid" 2>/dev/null
  wait "$pid" 2>/dev/null
  pid=

  case $status in
    exited)
      answered 1 && answered 2 && status=ok
      if [ "$status" != ok ]; then
        printf 'export.sh: the server stopped before it answered both requests\n' >&2
        if [ -s "$tmp/stderr" ]; then
          printf 'Its last messages:\n' >&2
          tail -n 20 "$tmp/stderr" >&2
        fi
        exit 1
      fi
      ;;
    timeout)
      missing=
      answered 1 || missing="initialize"
      answered 2 || missing="${missing:+$missing and }tools/list"
      fail "no answer to $missing after $timeout seconds; raise -t if the server needs longer to start"
      ;;
  esac
  grep '^[[:space:]]*{.*"id"[[:space:]]*:[[:space:]]*[12][[:space:]]*[,}]' "$tmp/raw" > "$tmp/export"
}

post() {
  curl -fsS --max-time "$timeout" -D "$tmp/response-headers" \
    -H 'Content-Type: application/json' \
    -H 'Accept: application/json, text/event-stream' \
    -H "MCP-Protocol-Version: $version" \
    ${session:+-H "Mcp-Session-Id: $session"} \
    -H @"$tmp/headers" \
    --data "$1" "$url"
}

from_url() {
  url=$1
  [ $# -eq 1 ] || fail "give one URL, or -- before a command"
  command -v curl > /dev/null || fail "curl is needed for a server at an HTTP address"
  session=
  post "$initialize" > "$tmp/export" || fail "the initialize request failed; see curl's message above"
  session=$(grep -i '^mcp-session-id:' "$tmp/response-headers" | cut -d: -f2- | tr -d ' \r')
  post "$initialized" > /dev/null || fail "the notifications/initialized request failed; see curl's message above"
  post "$list" >> "$tmp/export" || fail "the tools/list request failed; see curl's message above"
}

case ${1:-} in
  http://*|https://*) from_url "$@" ;;
  *) from_command "$@" ;;
esac

[ -s "$tmp/export" ] || fail "the server sent nothing"
mv -f "$tmp/export" "$out" || fail "cannot write $out"
printf 'Saved %s\n' "$out" >&2
