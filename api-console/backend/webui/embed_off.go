//go:build !release

package webui

import "net/http"

// Enabled 表示当前二进制是否内嵌了前端（仅 -tags release 构建时为 true）。
const Enabled = false

// Handler 开发模式下不提供前端，页面由 Vite (5173) 提供。
func Handler() http.Handler { return nil }
