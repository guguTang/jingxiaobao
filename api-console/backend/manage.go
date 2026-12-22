package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func requestIDFromPath(path string) (int, bool) {
	path = strings.TrimPrefix(path, "/api/requests")
	path = strings.Trim(path, "/")
	if path == "" || strings.Contains(path, "/") {
		return 0, false
	}
	id, err := strconv.Atoi(path)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func readJSONMap(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil {
		return nil, err
	}
	return obj, nil
}

func writeJSONFile(path string, obj any) error {
	b, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func indexRequests(idx map[string]any) []any {
	raw, _ := idx["requests"].([]any)
	if raw == nil {
		return []any{}
	}
	return raw
}

func itemID(item map[string]any) int {
	switch v := item["id"].(type) {
	case float64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	default:
		return 0
	}
}

func findIndexMap(idx map[string]any, id int) (int, map[string]any) {
	for i, raw := range indexRequests(idx) {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if itemID(item) == id {
			return i, item
		}
	}
	return -1, nil
}

func safeRecordPath(rel string) (string, error) {
	if rel == "" || strings.Contains(rel, "..") {
		return "", fmt.Errorf("记录文件路径无效")
	}
	full := filepath.Join(rootDir, rel)
	cleanRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return "", err
	}
	cleanFull, err := filepath.Abs(full)
	if err != nil {
		return "", err
	}
	if cleanFull != cleanRoot && !strings.HasPrefix(cleanFull, cleanRoot+string(os.PathSeparator)) {
		return "", fmt.Errorf("记录文件路径无效")
	}
	return cleanFull, nil
}

func handleDeleteRequest(w http.ResponseWriter, id int) {
	// DB 同步删除在文件删除成功后执行
	idxPath := filepath.Join(rootDir, "index.json")
	idx, err := readJSONMap(idxPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	pos, item := findIndexMap(idx, id)
	if item == nil {
		writeJSON(w, 404, map[string]any{"error": "没有这条记录"})
		return
	}
	reqs := indexRequests(idx)
	reqs = append(reqs[:pos], reqs[pos+1:]...)
	idx["requests"] = reqs
	idx["count"] = len(reqs)
	if err := writeJSONFile(idxPath, idx); err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	if rel, _ := item["file"].(string); rel != "" {
		if src, err := safeRecordPath(rel); err == nil {
			dir := filepath.Join(rootDir, "deleted-records")
			_ = os.MkdirAll(dir, 0o755)
			_ = os.Rename(src, filepath.Join(dir, filepath.Base(src)))
		}
	}
	_ = dbDeleteSavedRequest(id)
	writeJSON(w, 200, map[string]any{"ok": true, "id": id})
}

func handleRenameRequest(w http.ResponseWriter, r *http.Request, id int) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 100_000))
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": "读取失败"})
		return
	}
	var body struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, 400, map[string]any{"error": "请求格式不对"})
		return
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		writeJSON(w, 400, map[string]any{"error": "名称不能为空"})
		return
	}
	idxPath := filepath.Join(rootDir, "index.json")
	idx, err := readJSONMap(idxPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	_, item := findIndexMap(idx, id)
	if item == nil {
		writeJSON(w, 404, map[string]any{"error": "没有这条记录"})
		return
	}
	item["title"] = title
	if err := writeJSONFile(idxPath, idx); err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": id, "title": title})
}

type saveHeader struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Enabled *bool  `json:"enabled"`
}

type saveReq struct {
	Method  string       `json:"method"`
	URL     string       `json:"url"`
	Headers []saveHeader `json:"headers"`
	Body    *string      `json:"body"`
}

func handleSaveRequest(w http.ResponseWriter, r *http.Request, id int) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 2_000_000))
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": "读取失败"})
		return
	}
	var req saveReq
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSON(w, 400, map[string]any{"error": "请求格式不对"})
		return
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = "GET"
	}
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
	default:
		writeJSON(w, 400, map[string]any{"error": "不支持的方法 " + method})
		return
	}
	parsed, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		writeJSON(w, 400, map[string]any{"error": "地址无效"})
		return
	}

	idxPath := filepath.Join(rootDir, "index.json")
	idx, err := readJSONMap(idxPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	_, item := findIndexMap(idx, id)
	if item == nil {
		writeJSON(w, 404, map[string]any{"error": "没有这条记录"})
		return
	}
	rel, _ := item["file"].(string)
	recPath, err := safeRecordPath(rel)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	rec, err := readJSONMap(recPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}

	origHeaders := map[string]string{}
	if hs, ok := rec["headers"].([]any); ok {
		for _, h := range hs {
			hm, ok := h.(map[string]any)
			if !ok {
				continue
			}
			name, _ := hm["name"].(string)
			value, _ := hm["value"].(string)
			origHeaders[strings.ToLower(name)] = value
		}
	}
	headers := []map[string]any{}
	for _, h := range req.Headers {
		name := strings.TrimSpace(h.Name)
		if name == "" {
			continue
		}
		value := h.Value
		low := strings.ToLower(name)
		if secretHeaders[low] && (value == "" || value == maskText) {
			if orig, ok := origHeaders[low]; ok {
				value = orig
			}
		}
		headers = append(headers, map[string]any{"name": name, "value": value})
	}

	var originalBody *string
	if s, ok := rec["body"].(string); ok {
		originalBody = &s
	}
	if req.Body == nil || strings.TrimSpace(*req.Body) == "" {
		rec["body"] = nil
	} else {
		text := restoreBody(*req.Body, originalBody)
		rec["body"] = text
	}
	rec["method"] = method
	rec["url"] = parsed.String()
	rec["headers"] = headers
	if err := writeJSONFile(recPath, rec); err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}

	item["method"] = method
	item["url"] = parsed.String()
	if err := writeJSONFile(idxPath, idx); err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	syncSavedRequestFromDisk(id)
	writeJSON(w, 200, map[string]any{"ok": true, "id": id, "method": method, "url": parsed.String()})
}

func savedTitle(item IndexItem) string {
	if strings.TrimSpace(item.Title) != "" {
		return item.Title
	}
	return endpointInfo(item.URL).Title
}

func handleCreateFromCurl(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 2_000_000))
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": "读取失败"})
		return
	}
	var body struct {
		Curl  string `json:"curl"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		writeJSON(w, 400, map[string]any{"error": "请求格式不对"})
		return
	}
	parsed, err := parseCurl(body.Curl)
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}

	idxPath := filepath.Join(rootDir, "index.json")
	idx, err := readJSONMap(idxPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	maxID := 0
	for _, rawItem := range indexRequests(idx) {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		if id := itemID(item); id > maxID {
			maxID = id
		}
	}
	id := maxID + 1
	name := fmt.Sprintf("%02d-curl", id)
	rel := filepath.Join("records", name+".json")
	headers := []map[string]any{}
	for _, h := range parsed.Headers {
		headers = append(headers, map[string]any{"name": h.Name, "value": h.Value})
	}
	now := time.Now().Format(time.RFC3339)
	rec := map[string]any{
		"id": id, "name": name, "capturedAt": now,
		"method": parsed.Method, "url": parsed.URL, "kind": "curl",
		"headers": headers, "originalStatus": 0, "originalResponseFile": "",
	}
	if parsed.Body != nil {
		rec["body"] = *parsed.Body
	} else {
		rec["body"] = nil
	}
	recPath := filepath.Join(rootDir, rel)
	if err := os.MkdirAll(filepath.Dir(recPath), 0o755); err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	if err := writeJSONFile(recPath, rec); err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	item := map[string]any{
		"id": id, "file": filepath.ToSlash(rel), "capturedAt": now,
		"method": parsed.Method, "url": parsed.URL, "originalStatus": 0, "kind": "curl",
	}
	if title := strings.TrimSpace(body.Title); title != "" {
		item["title"] = title
	}
	reqs := append(indexRequests(idx), item)
	idx["requests"] = reqs
	idx["count"] = len(reqs)
	if err := writeJSONFile(idxPath, idx); err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	title := strings.TrimSpace(body.Title)
	if title == "" {
		title = savedTitle(IndexItem{URL: parsed.URL})
	}
	if title == "" {
		if u, err := url.Parse(parsed.URL); err == nil && u.Path != "" {
			title = u.Path
		} else {
			title = parsed.URL
		}
		item["title"] = title
		idx["requests"] = reqs
		_ = writeJSONFile(idxPath, idx)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": id, "method": parsed.Method, "url": parsed.URL, "title": title})
}
