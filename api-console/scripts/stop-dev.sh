#!/usr/bin/env bash
# 停止 make all-dev 启动的前端和后端，以及同一项目里单独启动的前后端开发进程。
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"

cwd_of() {
  lsof -a -p "$1" -d cwd -Fn 2>/dev/null | awk '/^n/ { print substr($0, 2); exit }'
}

collect() {
  local pid cmd cwd
  while read -r pid cmd; do
    [[ -z "${pid:-}" ]] && continue
    case "$cmd" in
      *Cursor*|*cursor*) continue ;;
    esac
    case "$cmd" in
      *"$ROOT/scripts/dev.sh"*)
        echo "$pid"
        ;;
      *"$ROOT/backend/tmp/jxb-api"*)
        echo "$pid"
        ;;
      *"$ROOT/frontend/node_modules/.bin/vite"*)
        echo "$pid"
        ;;
      *"air -c .air.toml"*)
        if [[ "$cmd" == *"$ROOT"* ]]; then
          echo "$pid"
        else
          cwd="$(cwd_of "$pid")"
          if [[ "$cwd" == "$ROOT/backend" || "$cwd" == "$ROOT" ]]; then
            echo "$pid"
          fi
        fi
        ;;
      *"make all-dev"*|*"make backend-dev"*|*"make frontend-dev"*|*"npm run dev"*)
        cwd="$(cwd_of "$pid")"
        case "$cwd" in
          "$ROOT"|"$ROOT/frontend"|"$ROOT/backend")
            echo "$pid"
            ;;
        esac
        ;;
    esac
  done < <(ps -axo pid=,command=)
}

unique_pids() {
  collect | awk 'NF && !seen[$1]++ { print $1 }'
}

PIDS="$(unique_pids | tr '\n' ' ')"
PIDS="$(echo "$PIDS" | xargs echo || true)"

if [[ -z "${PIDS}" ]]; then
  echo "没有正在运行的 all-dev 前后端"
  exit 0
fi

echo "正在停止: $PIDS"
for pid in $PIDS; do
  cmd="$(ps -p "$pid" -o command= 2>/dev/null || true)"
  case "$cmd" in
    *scripts/dev.sh*|*"make all-dev"*)
      kill -TERM "$pid" 2>/dev/null || true
      ;;
  esac
done

sleep 1

LEFT="$(unique_pids | tr '\n' ' ')"
LEFT="$(echo "$LEFT" | xargs echo || true)"
if [[ -n "${LEFT}" ]]; then
  kill -TERM $LEFT 2>/dev/null || true
  sleep 1
fi

LEFT="$(unique_pids | tr '\n' ' ')"
LEFT="$(echo "$LEFT" | xargs echo || true)"
if [[ -n "${LEFT}" ]]; then
  kill -KILL $LEFT 2>/dev/null || true
  sleep 0.5
fi

LEFT="$(unique_pids | tr '\n' ' ')"
LEFT="$(echo "$LEFT" | xargs echo || true)"
if [[ -n "${LEFT}" ]]; then
  echo "仍有进程未退出: $LEFT" >&2
  exit 1
fi

echo "已停止 all-dev 的前端和后端"
