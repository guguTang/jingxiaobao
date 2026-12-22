#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
export PATH="$HOME/go/bin:/usr/local/go/bin:$PATH"
export PATH="$HOME/.nvm/versions/node/v22.15.0/bin:$PATH"

cleanup() {
  local pids
  pids="$(jobs -p 2>/dev/null || true)"
  if [[ -n "$pids" ]]; then
    kill $pids 2>/dev/null || true
    wait $pids 2>/dev/null || true
  fi
}
trap cleanup EXIT INT TERM

cd "$ROOT/backend"
if [[ ! -x "$(command -v air)" ]]; then
  echo "未找到 air，请先执行: go install github.com/air-verse/air@latest" >&2
  exit 1
fi
echo "[backend] air 热更新 -> http://127.0.0.1:8765/"
air -c .air.toml -- -host 127.0.0.1 -port 8765 -root "$ROOT" &

cd "$ROOT/frontend"
if [[ ! -d node_modules ]]; then
  echo "[frontend] 安装依赖..."
  npm install
fi
echo "[frontend] Vite 热更新 -> http://127.0.0.1:5173/"
npm run dev -- --host 127.0.0.1 --port 5173 &

wait
