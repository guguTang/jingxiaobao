#!/usr/bin/env bash
# 构建发布版：前端 Vite 产物 -> 拷入 backend/webui/dist -> Go embed (-tags release) 交叉编译
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
export PATH="$HOME/go/bin:/usr/local/go/bin:$HOME/.nvm/versions/node/v22.15.0/bin:$PATH"
OUT="$ROOT/release"
VERSION="$(date +%Y%m%d-%H%M%S)"

echo "[1/4] 构建前端..."
cd "$ROOT/frontend"
[[ -d node_modules ]] || npm install
npm run build

echo "[2/4] 拷贝前端产物到 backend/webui/dist ..."
DIST="$ROOT/backend/webui/dist"
find "$DIST" -mindepth 1 ! -name .keep -exec rm -rf {} +
cp -R "$ROOT/frontend/dist/." "$DIST/"

echo "[3/4] 交叉编译 Go（CGO_ENABLED=0, -tags release）..."
mkdir -p "$OUT"
STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT
cd "$ROOT/backend"
TARGETS="darwin/arm64 darwin/amd64 windows/amd64 windows/arm64 linux/amd64 linux/arm64"
for t in $TARGETS; do
  os="${t%/*}"; arch="${t#*/}"
  ext=""; [[ "$os" == windows ]] && ext=".exe"
  name="jxb-api-${os}-${arch}"
  pkg="$STAGE/$name"
  mkdir -p "$pkg"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -tags release \
    -ldflags "-s -w -X main.builtinRoot=$ROOT" \
    -o "$pkg/$name$ext" .
  {
    echo "京小宝接口控制台 发布版 ($os/$arch)  构建时间 $VERSION"
    echo
    echo "启动："
    if [[ "$os" == windows ]]; then
      echo "  双击 $name.exe，或在命令行运行: $name.exe"
    else
      echo "  ./$name$ext      （macOS 也可在 Finder 中双击）"
    fi
    echo "  指定端口: $name$ext -port 8790"
    echo "  指定数据目录: $name$ext -root /path/to/api-console   （或环境变量 JXB_ROOT）"
    echo
    echo "打开 http://127.0.0.1:8765/ 即可使用页面和接口，不需要另起 Vite。"
    echo "注意：开发服务 (make all-dev) 也占用 8765，同时运行时请用 -port 换端口。"
    echo
    echo "数据目录按以下顺序查找："
    echo "  1. -root 参数  2. 环境变量 JXB_ROOT"
    echo "  3. 当前目录、当前目录的上一级（需有 index.json 或 data/jingxiaobao.db）"
    echo "  4. 可执行文件所在目录、其上一级"
    echo "  5. 构建这批程序的电脑上的项目目录: ${ROOT}（仅在该电脑上存在时生效）"
    echo "  6. 都没有时，使用可执行文件所在目录，在其下新建 data/jingxiaobao.db"
    echo "数据库: <数据目录>/data/jingxiaobao.db；登录身份列表来自 <数据目录>/../auth-profile/profiles"
    echo "可用环境变量 JXB_DB_DRIVER=postgres + JXB_DB_DSN 切换 PostgreSQL。"
    echo
    echo "本压缩包只包含程序，不包含数据库、登录身份等本机数据。"
  } > "$pkg/README.txt"
  rm -f "$OUT/$name.zip"
  (cd "$STAGE" && zip -qr "$OUT/$name.zip" "$name")
  cp "$pkg/$name$ext" "$OUT/$name$ext"
done

echo "[4/4] 完成，产物在 $OUT"
ls -lh "$OUT"
