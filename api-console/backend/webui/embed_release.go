//go:build release

package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// Enabled 表示当前二进制是否内嵌了前端（仅 -tags release 构建时为 true）。
const Enabled = true

// dist 目录由 make release 在构建前从 frontend/dist 拷贝过来。
//
//go:embed all:dist
var distFS embed.FS

// Handler 提供内嵌的前端静态文件；未知路径回退到 index.html（前端使用 hash 路由）。
func Handler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(err)
	}
	files := http.FileServer(http.FS(sub))
	index, _ := fs.ReadFile(sub, "index.html")
	serveIndex := func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if p == "" || p == "index.html" {
			serveIndex(w)
			return
		}
		if st, err := fs.Stat(sub, p); err == nil && !st.IsDir() {
			if strings.HasPrefix(p, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		serveIndex(w)
	})
}
