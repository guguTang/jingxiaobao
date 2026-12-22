#!/bin/bash
# 停止京小宝接口回放网页服务
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
PID_FILE="$ROOT/.server.pid"
PORT="8765"

is_our_server() {
  local pid="$1"
  [[ "$pid" =~ ^[0-9]+$ ]] || return 1
  kill -0 "$pid" 2>/dev/null || return 1
  local cmd cwd
  cmd="$(ps -p "$pid" -o command= 2>/dev/null || true)"
  [[ "$cmd" == *server.py* ]] || return 1
  cwd="$(lsof -a -p "$pid" -d cwd -Fn 2>/dev/null | awk '/^n/ { print substr($0, 2); exit }')"
  [[ "$cwd" == "$ROOT" ]] || return 1
  return 0
}

listener_pid() {
  lsof -nP -t -iTCP:"$PORT" -sTCP:LISTEN 2>/dev/null | head -1 || true
}

pids=()
if [[ -f "$PID_FILE" ]]; then
  saved="$(tr -d '[:space:]' < "$PID_FILE" || true)"
  if is_our_server "$saved"; then
    pids+=("$saved")
  fi
fi

existing="$(listener_pid)"
if [[ -n "$existing" ]] && is_our_server "$existing"; then
  already=0
  for pid in "${pids[@]+"${pids[@]}"}"; do
    [[ "$pid" == "$existing" ]] && already=1
  done
  if [[ "$already" -eq 0 ]]; then
    pids+=("$existing")
  fi
fi

if [[ ${#pids[@]} -eq 0 ]]; then
  rm -f "$PID_FILE"
  echo "服务没有在运行"
  exit 0
fi

for pid in "${pids[@]}"; do
  kill "$pid" 2>/dev/null || true
done

for _ in $(seq 1 25); do
  alive=0
  for pid in "${pids[@]}"; do
    if kill -0 "$pid" 2>/dev/null; then
      alive=1
    fi
  done
  [[ "$alive" -eq 0 ]] && break
  sleep 0.2
done

for pid in "${pids[@]}"; do
  if kill -0 "$pid" 2>/dev/null && is_our_server "$pid"; then
    kill -9 "$pid" 2>/dev/null || true
  fi
done

rm -f "$PID_FILE"
echo "服务已停止，PID ${pids[*]}"
