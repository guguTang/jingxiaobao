package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"jingxiaobao-api-replay/webui"
	"regexp"
	"strings"
)

const maskText = "••••"

var (
	rootDir           string
	stampRE           = regexp.MustCompile(`^\d{8}-\d{6}$`)
	secretHeaders     = map[string]bool{"authorization": true, "cookie": true, "set-cookie": true, "x-api-key": true, "token": true, "x-dt-accesstoken": true}
	skipHeaders       = map[string]bool{"host": true, "connection": true, "content-length": true, "accept-encoding": true}
	sensitiveBodyKeys = map[string]bool{"api_key": true, "token": true, "authorization": true, "password": true}
	privateKeys       = map[string]bool{"api_key": true, "token": true, "authorization": true, "password": true, "contactphone": true, "address": true, "activityaddress": true, "poiaddress": true}
)

type IndexFile struct {
	AppID    string      `json:"appid"`
	Name     string      `json:"name"`
	Count    int         `json:"count"`
	Requests []IndexItem `json:"requests"`
}

type IndexItem struct {
	ID             int    `json:"id"`
	File           string `json:"file"`
	CapturedAt     string `json:"capturedAt"`
	Method         string `json:"method"`
	URL            string `json:"url"`
	OriginalStatus int    `json:"originalStatus"`
	Kind           string `json:"kind"`
	Title          string `json:"title,omitempty"`
}

type HeaderKV struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type OtherSample struct {
	CapturedAt string `json:"capturedAt"`
	URL        string `json:"url"`
	Status     int    `json:"status"`
	Note       string `json:"note"`
	Response   string `json:"response"`
}

type Record struct {
	ID                   int           `json:"id"`
	Name                 string        `json:"name"`
	CapturedAt           string        `json:"capturedAt"`
	Method               string        `json:"method"`
	URL                  string        `json:"url"`
	Headers              []HeaderKV    `json:"headers"`
	Body                 *string       `json:"body"`
	OriginalStatus       int           `json:"originalStatus"`
	OriginalResponseFile string        `json:"originalResponseFile"`
	Kind                 string        `json:"kind"`
	OtherSamples         []OtherSample `json:"otherSamples"`
}

func main() { // air-check
	host := flag.String("host", "127.0.0.1", "listen host")
	port := flag.Int("port", 8765, "listen port")
	root := flag.String("root", "", "project root containing index.json")
	flag.Parse()

	if releaseBuild {
		rootDir = resolveRootRelease(*root)
	} else if *root != "" {
		rootDir = *root
	} else {
		cwd, _ := os.Getwd()
		candidates := []string{cwd, filepath.Join(cwd, "..")}
		if filepath.Base(cwd) == "backend" {
			candidates = []string{filepath.Dir(cwd), cwd}
		}
		rootDir = cwd
		for _, c := range candidates {
			if _, err := os.Stat(filepath.Join(c, "index.json")); err == nil {
				rootDir, _ = filepath.Abs(c)
				break
			}
		}
	}
	abs, err := filepath.Abs(rootDir)
	if err != nil {
		log.Fatal(err)
	}
	rootDir = abs
	if _, err := os.Stat(filepath.Join(rootDir, "index.json")); err != nil {
		if releaseBuild {
			// 发布版允许没有 index.json：数据以 data/jingxiaobao.db 为准
			_ = os.MkdirAll(rootDir, 0o755)
			log.Printf("index.json not found under %s（发布版继续启动，数据使用 data/jingxiaobao.db）", rootDir)
		} else {
			log.Fatalf("index.json not found under %s", rootDir)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/requests", handleRequests)
	mux.HandleFunc("/api/requests/", handleRequests)
	mux.HandleFunc("/api/groups", handleGroups)
	mux.HandleFunc("/api/activity", handleActivity)
	mux.HandleFunc("/api/activity/", handleActivity)
	mux.HandleFunc("/api/mine/", handleMine)
	mux.HandleFunc("/api/auto-reserve", handleAutoReserve)
	mux.HandleFunc("/api/auto-reserve/", handleAutoReserve)
	mux.HandleFunc("/api/params", handleAllParams)
	mux.HandleFunc("/api/history", handleHistoryRoot)
	mux.HandleFunc("/api/history/", handleHistoryRoot)
	mux.HandleFunc("/api/replay", handleReplay)
	mux.HandleFunc("/api/invoke", handleInvoke)
	mux.HandleFunc("/api/debug", handleDebug)

	if webui.Enabled {
		// 发布版：同一个进程同时提供前端页面和 /api
		front := webui.Handler()
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, 404, map[string]any{"error": "接口不存在"})
				return
			}
			front.ServeHTTP(w, r)
		})
	}

	if err := initDB(); err != nil {
		log.Fatalf("initDB: %v", err)
	}
	if err := migrateFilesToDBIfNeeded(); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	initAutoReserve()
	startAutoReserveLogCleanup()

	addr := fmt.Sprintf("%s:%d", *host, *port)
	log.Printf("API service http://%s/ root=%s", addr, rootDir)
	if err := http.ListenAndServe(addr, withCORS(mux)); err != nil {
		log.Fatal(err)
	}
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PUT,PATCH,DELETE,OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, "{\"error\":\"encode failed\"}", 500)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_, _ = w.Write(raw)
}

func readTextRel(rel string) string {
	if rel == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(rootDir, rel))
	if err != nil {
		return ""
	}
	return string(b)
}

func maskHeaderValue(name, value string) string {
	return value
}

// 本地工具按用户要求显示原文，不再对 body / 响应做 •••• 掩码。
func maskBody(body string, keys map[string]bool) string {
	return body
}

func maskBodyLegacy(body string, keys map[string]bool) string {
	if body == "" {
		return body
	}
	if keys == nil {
		keys = sensitiveBodyKeys
	}
	var data any
	if err := json.Unmarshal([]byte(body), &data); err != nil {
		re := regexp.MustCompile(`("api_key"\s*:\s*")[^"]*(")`)
		return re.ReplaceAllString(body, "${1}"+maskText+"${2}")
	}
	out, err := json.Marshal(walkMask(data, keys))
	if err != nil {
		return body
	}
	return string(out)
}

func walkMask(node any, keys map[string]bool) any {
	switch n := node.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, v := range n {
			if keys[strings.ToLower(k)] {
				out[k] = maskText
			} else {
				out[k] = walkMask(v, keys)
			}
		}
		return out
	case []any:
		out := make([]any, len(n))
		for i, v := range n {
			out[i] = walkMask(v, keys)
		}
		return out
	default:
		return n
	}
}

func publicParams(rec *Record) []ParamDef {
	out := describeParams(rec)
	for i := range out {
		_ = out[i].Sensitive // 参数示例也显示原文
	}
	return out
}

func publicRecord(item *IndexItem) (map[string]any, error) {
	rec, err := loadRecord(item)
	if err != nil {
		return nil, err
	}
	headers := []map[string]any{}
	for _, h := range rec.Headers {
		headers = append(headers, map[string]any{
			"name": h.Name, "value": maskHeaderValue(h.Name, h.Value),
			"secret": secretHeaders[strings.ToLower(h.Name)],
		})
	}
	body := ""
	if rec.Body != nil {
		body = *rec.Body
	}
	original := readTextRel(rec.OriginalResponseFile)
	meta := endpointInfo(rec.URL)
	samples := []map[string]any{}
	for _, s := range rec.OtherSamples {
		samples = append(samples, map[string]any{
			"capturedAt": s.CapturedAt, "url": s.URL, "status": s.Status, "note": s.Note,
			"response": maskBody(s.Response, privateKeys),
		})
	}
	return map[string]any{
		"id": rec.ID, "name": rec.Name, "capturedAt": rec.CapturedAt,
		"method": rec.Method, "url": rec.URL, "kind": rec.Kind,
		"originalStatus": rec.OriginalStatus, "headers": headers,
		"body": maskBody(body, privateKeys), "hasBody": body != "",
		"originalResponse": maskBody(original, privateKeys),
		"title":            savedTitle(*item), "writesData": meta.Writes,
		"params": publicParams(rec), "otherSamples": samples,
	}, nil
}

func listRequests() (map[string]any, error) {
	idx, err := loadIndex()
	if err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	for _, item := range idx.Requests {
		meta := endpointInfo(item.URL)
		rows = append(rows, map[string]any{
			"id": item.ID, "method": item.Method, "url": item.URL, "kind": item.Kind,
			"capturedAt": item.CapturedAt, "originalStatus": item.OriginalStatus,
			"title": savedTitle(item), "writesData": meta.Writes,
		})
	}
	return map[string]any{"appid": idx.AppID, "name": idx.Name, "requests": rows}, nil
}
