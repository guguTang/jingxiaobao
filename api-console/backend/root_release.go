//go:build release

package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
)

const releaseBuild = true

// builtinRoot 由 make release 通过 -ldflags "-X main.builtinRoot=..." 写入构建机器上的项目目录。
var builtinRoot string

func looksLikeRoot(dir string) bool {
	if dir == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "index.json")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, "data", "jingxiaobao.db")); err == nil {
		return true
	}
	return false
}

func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return filepath.Dir(exe)
}

// resolveRootRelease：发布版的数据目录定位。
// 顺序：-root 参数 > JXB_ROOT 环境变量 > 当前目录及其上级 > 可执行文件所在目录及其上级
// > 构建时写入的项目目录（仅当该目录在本机存在）> 可执行文件所在目录（没有 index.json 也可启动，使用旁边的 data/）。
func resolveRootRelease(flagRoot string) string {
	if flagRoot != "" {
		abs, _ := filepath.Abs(flagRoot)
		return abs
	}
	if env := strings.TrimSpace(os.Getenv("JXB_ROOT")); env != "" {
		abs, _ := filepath.Abs(env)
		return abs
	}
	var cands []string
	if cwd, err := os.Getwd(); err == nil {
		cands = append(cands, cwd, filepath.Dir(cwd))
	}
	ed := exeDir()
	if ed != "" {
		cands = append(cands, ed, filepath.Dir(ed))
	}
	if builtinRoot != "" {
		cands = append(cands, builtinRoot)
	}
	for _, c := range cands {
		if looksLikeRoot(c) {
			abs, _ := filepath.Abs(c)
			return abs
		}
	}
	if ed != "" {
		log.Printf("未找到已有数据目录，使用可执行文件所在目录作为数据目录: %s", ed)
		return ed
	}
	cwd, _ := os.Getwd()
	return cwd
}
