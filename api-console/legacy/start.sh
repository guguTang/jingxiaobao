#!/bin/bash
# 启动京小宝接口回放网页服务
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
PID_FILE="$ROOT/.server.pid"
LOG_FILE="$ROOT/server.log"
HOST="127.0.0.1"
PORT="8765"
URL="http://${HOST}:${PORT}/"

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

if [[ -f "$PID_FILE" ]]; then
  old="$(tr -d '[:space:]' < "$PID_FILE" || true)"
  if is_our_server "$old"; then
    echo "服务已在运行，PID ${old}"
    echo "页面: ${URL}"
    exit 0
  fi
  rm -f "$PID_FILE"
fi

existing="$(listener_pid)"
if [[ -n "$existing" ]]; then
  if is_our_server "$existing"; then
    echo "$existing" > "$PID_FILE"
    echo "服务已在运行，PID ${existing}"
    echo "页面: ${URL}"
    exit 0
  fi
  echo "端口 ${PORT} 已被其他进程占用，PID ${existing}" >&2
  exit 1
fi

cd "$ROOT"
nohup python3 server.py --host "$HOST" --port "$PORT" >> "$LOG_FILE" 2>&1 &
pid=$!
echo "$pid" > "$PID_FILE"

for _ in $(seq 1 30); do
  if curl -fsS -o /dev/null "$URL" 2>/dev/null; then
    echo "服务已启动，PID ${pid}"
    echo "页面: ${URL}"
    exit 0
  fi
  if ! kill -0 "$pid" 2>/dev/null; then
    echo "服务启动失败，日志见 ${LOG_FILE}" >&2
    rm -f "$PID_FILE"
    exit 1
  fi
  sleep 0.2
done

echo "服务进程已启动，但页面暂时没有响应。PID ${pid}，日志见 ${LOG_FILE}" >&2
exit 1
