
package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func handleRequests(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		id, ok := requestIDFromPath(r.URL.Path)
		if !ok {
			if r.Method == http.MethodPost && strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/requests"), "/") == "" {
				handleCreateFromCurl(w, r)
				return
			}
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		switch r.Method {
		case http.MethodDelete:
			handleDeleteRequest(w, id)
		case http.MethodPatch:
			handleRenameRequest(w, r, id)
		case http.MethodPut:
			handleSaveRequest(w, r, id)
		default:
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		}
		return
	}
	// /api/requests or /api/requests/{id} — Go 1.22+ patterns; also support path suffix manually
	path := strings.TrimPrefix(r.URL.Path, "/api/requests")
	path = strings.Trim(path, "/")
	if path == "" {
		data, err := listRequests()
		if err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, 200, data)
		return
	}
	id, err := strconv.Atoi(path)
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": "没有这个地址"})
		return
	}
	item, err := findItem(id)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	if item == nil {
		writeJSON(w, 404, map[string]any{"error": "没有这条记录"})
		return
	}
	rec, err := publicRecord(item)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, 200, rec)
}

func handleAllParams(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	idx, err := loadIndex()
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	rows := []map[string]any{}
	for _, it := range idx.Requests {
		rec, err := loadRecord(&it)
		if err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		rows = append(rows, map[string]any{"id": it.ID, "params": publicParams(rec)})
	}
	writeJSON(w, 200, map[string]any{"requests": rows})
}

func handleHistoryRoot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/history")
	path = strings.Trim(path, "/")
	if path == "" {
		writeJSON(w, 200, map[string]any{"runs": listHistory()})
		return
	}
	if !stampRE.MatchString(path) {
		writeJSON(w, 400, map[string]any{"error": "结果编号无效"})
		return
	}
	data, err := loadHistory(path)
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": "没有这次回放结果"})
		return
	}
	writeJSON(w, 200, data)
}

type replayReq struct {
	IDs          []int                    `json:"ids"`
	Overrides    map[string]map[string]any `json:"overrides"`
	ConfirmWrite bool                     `json:"confirmWrite"`
}

type invokeReq struct {
	ID           int                    `json:"id"`
	Params       map[string]interface{} `json:"params"`
	Omit         []string               `json:"omit"`
	ConfirmWrite bool                   `json:"confirmWrite"`
}

func handleReplay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1_000_000))
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": "读取失败"})
		return
	}
	var req replayReq
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSON(w, 400, map[string]any{"error": "修改内容格式不对"})
		return
	}
	if len(req.IDs) == 0 {
		writeJSON(w, 400, map[string]any{"error": "请选择要回放的接口"})
		return
	}
	result, err := replayRecords(req.IDs, req.Overrides, req.ConfirmWrite, 20*time.Second)
	if err != nil {
		var pe *permError
		if errors.As(err, &pe) {
			writeJSON(w, 409, map[string]any{"error": pe.Error(), "needConfirm": true})
			return
		}
		writeJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, 200, result)
}

func handleInvoke(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1_000_000))
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": "读取失败"})
		return
	}
	var req invokeReq
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSON(w, 400, map[string]any{"error": "参数格式不对"})
		return
	}
	if req.Params == nil {
		req.Params = map[string]interface{}{}
	}
	if req.Omit == nil {
		req.Omit = []string{}
	}
	result, err := invokeWithParams(req.ID, req.Params, req.Omit, req.ConfirmWrite, 20*time.Second)
	if err != nil {
		var pe *permError
		if errors.As(err, &pe) {
			writeJSON(w, 409, map[string]any{"error": pe.Error(), "needConfirm": true})
			return
		}
		writeJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, 200, result)
}

type permError struct{ msg string }

func (e *permError) Error() string { return e.msg }

func directClient(timeout time.Duration) *http.Client {
	transport := &http.Transport{
		Proxy: nil, // bypass system proxy (Charles)
		DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
	}
	return &http.Client{Timeout: timeout, Transport: transport}
}

func buildHeaders(rec *Record, dropAuth bool) http.Header {
	h := http.Header{}
	for _, item := range rec.Headers {
		name := item.Name
		low := strings.ToLower(name)
		if skipHeaders[low] {
			continue
		}
		if dropAuth && secretHeaders[low] {
			continue
		}
		h.Set(name, item.Value)
	}
	return h
}

func sendRequest(method, rawURL string, headers http.Header, body *string, timeout time.Duration) (int, string, error) {
	var bodyReader io.Reader
	if body != nil && *body != "" {
		bodyReader = strings.NewReader(*body)
	}
	req, err := http.NewRequest(method, rawURL, bodyReader)
	if err != nil {
		return 0, "", err
	}
	for k, vals := range headers {
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}
	resp, err := directClient(timeout).Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, "", err
	}
	return resp.StatusCode, string(raw), nil
}

func diffPaths(a, b any, path string) []string {
	if path == "" {
		path = ""
	}
	switch av := a.(type) {
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok {
			if path == "" {
				return []string{"/"}
			}
			return []string{path}
		}
		keys := map[string]bool{}
		for k := range av {
			keys[k] = true
		}
		for k := range bv {
			keys[k] = true
		}
		var sorted []string
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		var diffs []string
		for _, k := range sorted {
			child := path + "/" + k
			_, ina := av[k]
			_, inb := bv[k]
			if !ina || !inb {
				diffs = append(diffs, child)
				continue
			}
			diffs = append(diffs, diffPaths(av[k], bv[k], child)...)
		}
		return diffs
	case []any:
		bv, ok := b.([]any)
		if !ok {
			if path == "" {
				return []string{"/"}
			}
			return []string{path}
		}
		var diffs []string
		if len(av) != len(bv) {
			diffs = append(diffs, fmt.Sprintf("%s 长度 %d 与 %d", path, len(av), len(bv)))
		}
		n := len(av)
		if len(bv) < n {
			n = len(bv)
		}
		for i := 0; i < n; i++ {
			diffs = append(diffs, diffPaths(av[i], bv[i], fmt.Sprintf("%s[%d]", path, i))...)
		}
		return diffs
	default:
		if fmt.Sprintf("%v", a) != fmt.Sprintf("%v", b) {
			if path == "" {
				return []string{"/"}
			}
			return []string{path}
		}
		return nil
	}
}

func compareBodies(original, replayed string) map[string]any {
	if original == replayed {
		return map[string]any{"same": true, "diffs": []string{}}
	}
	var left, right any
	if err1 := json.Unmarshal([]byte(original), &left); err1 != nil {
		return map[string]any{"same": false, "diffs": []string{"响应正文不同"}}
	}
	if err2 := json.Unmarshal([]byte(replayed), &right); err2 != nil {
		return map[string]any{"same": false, "diffs": []string{"响应正文不同"}}
	}
	diffs := diffPaths(left, right, "")
	return map[string]any{"same": len(diffs) == 0, "diffs": diffs}
}

func replayRecords(ids []int, overrides map[string]map[string]any, confirmWrite bool, timeout time.Duration) (map[string]any, error) {
	idx, err := loadIndex()
	if err != nil {
		return nil, err
	}
	byID := map[int]*IndexItem{}
	for i := range idx.Requests {
		it := &idx.Requests[i]
		byID[it.ID] = it
	}
	var writers []string
	for _, id := range ids {
		if it, ok := byID[id]; ok && endpointInfo(it.URL).Writes {
			writers = append(writers, fmt.Sprintf("#%d", id))
		}
	}
	if len(writers) > 0 && !confirmWrite {
		return nil, &permError{msg: strings.Join(writers, "、") + " 会修改真实的报名数据，需要确认后才能回放"}
	}
	var missing []string
	for _, id := range ids {
		if _, ok := byID[id]; !ok {
			missing = append(missing, strconv.Itoa(id))
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("没有这些编号: %s", strings.Join(missing, ", "))
	}
	stamp := time.Now().Format("20060102-150405")
	outDir := filepath.Join(rootDir, "replay-results", stamp)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	results := []map[string]any{}
	for _, reqID := range ids {
		item := byID[reqID]
		rec, err := loadRecord(item)
		if err != nil {
			return nil, err
		}
		override := map[string]any{}
		if overrides != nil {
			if o, ok := overrides[strconv.Itoa(reqID)]; ok {
				override = o
			}
		}
		rawURL := rec.URL
		if u, ok := override["url"].(string); ok && u != "" {
			rawURL = u
		}
		parsed, err := url.Parse(rawURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, fmt.Errorf("#%d 的地址无效", reqID)
		}
		origHost := ""
		if p2, err := url.Parse(rec.URL); err == nil {
			origHost = p2.Host
		}
		dropAuth := parsed.Host != origHost
		var body *string = rec.Body
		if b, ok := override["body"]; ok && b != nil {
			s := fmt.Sprintf("%v", b)
			if bs, ok := b.(string); ok {
				s = bs
			}
			body = &s
		}
		status, text, sendErr := sendRequest(rec.Method, rawURL, buildHeaders(rec, dropAuth), body, timeout)
		var errStr any
		comparison := map[string]any{}
		original := readTextRel(rec.OriginalResponseFile)
		if sendErr != nil {
			errStr = sendErr.Error()
			status = 0
			text = ""
			comparison = map[string]any{"same": false, "diffs": []string{"回放失败"}}
		} else {
			errStr = nil
			comparison = compareBodies(original, text)
		}
		result := map[string]any{
			"id": rec.ID, "method": rec.Method, "url": rawURL, "kind": rec.Kind,
			"originalStatus": rec.OriginalStatus, "replayStatus": status, "error": errStr,
			"droppedAuth": dropAuth,
			"response": maskBody(text, privateKeys),
			"originalResponse": maskBody(original, privateKeys),
			"comparison": comparison,
			"replayedAt": time.Now().Format(time.RFC3339),
		}
		save := map[string]any{}
		for k, v := range result {
			if k != "originalResponse" {
				save[k] = v
			}
		}
		sb, _ := json.MarshalIndent(save, "", "  ")
		_ = os.WriteFile(filepath.Join(outDir, fmt.Sprintf("%02d.json", rec.ID)), sb, 0o644)
		results = append(results, result)
	}
	summary := []map[string]any{}
	for _, r := range results {
		summary = append(summary, map[string]any{
			"id": r["id"], "method": r["method"], "url": r["url"],
			"originalStatus": r["originalStatus"], "replayStatus": r["replayStatus"], "error": r["error"],
		})
	}
	sb, _ := json.MarshalIndent(summary, "", "  ")
	_ = os.WriteFile(filepath.Join(outDir, "summary.json"), sb, 0o644)
	return map[string]any{"stamp": stamp, "results": results}, nil
}

func coerceValue(raw interface{}, original interface{}, typ, name string) (interface{}, error) {
	s, ok := raw.(string)
	if !ok {
		return raw, nil
	}
	text := strings.TrimSpace(s)
	if typ == "array" || typ == "object" {
		var v interface{}
		if err := json.Unmarshal([]byte(text), &v); err != nil {
			return nil, fmt.Errorf("参数 %s 需要是合法的 JSON", name)
		}
		return v, nil
	}
	switch original.(type) {
	case []interface{}, map[string]interface{}:
		var v interface{}
		if err := json.Unmarshal([]byte(text), &v); err != nil {
			return nil, fmt.Errorf("参数 %s 需要是合法的 JSON", name)
		}
		return v, nil
	}
	if typ == "boolean" {
		l := strings.ToLower(text)
		if l == "true" || l == "1" {
			return true, nil
		}
		if l == "false" || l == "0" {
			return false, nil
		}
		return nil, fmt.Errorf("参数 %s 需要是 true 或 false", name)
	}
	if _, ok := original.(bool); ok {
		l := strings.ToLower(text)
		if l == "true" || l == "1" {
			return true, nil
		}
		if l == "false" || l == "0" {
			return false, nil
		}
		return nil, fmt.Errorf("参数 %s 需要是 true 或 false", name)
	}
	if typ == "integer" {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("参数 %s 需要是整数", name)
		}
		return n, nil
	}
	if f, ok := original.(float64); ok && f == float64(int64(f)) {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("参数 %s 需要是整数", name)
		}
		return n, nil
	}
	if typ == "number" {
		n, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, fmt.Errorf("参数 %s 需要是数字", name)
		}
		return n, nil
	}
	return raw, nil
}

func buildParamRequest(rec *Record, values map[string]interface{}, omit []string) (string, *string, error) {
	defsList := describeParams(rec)
	defs := map[string]ParamDef{}
	for _, p := range defsList {
		defs[p.Key] = p
	}
	omitSet := map[string]bool{}
	for _, k := range omit {
		omitSet[k] = true
		if _, ok := defs[k]; !ok {
			return "", nil, fmt.Errorf("这个接口没有这些参数: %s", k)
		}
	}
	for k := range values {
		if _, ok := defs[k]; !ok {
			return "", nil, fmt.Errorf("这个接口没有这些参数: %s", k)
		}
	}
	parsed, err := url.Parse(rec.URL)
	if err != nil {
		return "", nil, err
	}
	var newPairs []string
	for _, pair := range splitQuery(parsed.RawQuery) {
		name, value := pair[0], pair[1]
		key := "query." + name
		if omitSet[key] {
			continue
		}
		if raw, ok := values[key]; ok {
			if defs[key].Sensitive {
				if s, ok := raw.(string); ok && s == maskText {
					newPairs = append(newPairs, url.QueryEscape(name)+"="+url.QueryEscape(value))
					continue
				}
			}
			sv, ok := raw.(string)
			if !ok {
				b, _ := json.Marshal(raw)
				sv = string(b)
			}
			newPairs = append(newPairs, url.QueryEscape(name)+"="+url.QueryEscape(sv))
		} else {
			newPairs = append(newPairs, url.QueryEscape(name)+"="+url.QueryEscape(value))
		}
	}
	parsed.RawQuery = strings.Join(newPairs, "&")
	outURL := parsed.String()

	var outBody *string
	if rec.Body != nil && *rec.Body != "" {
		var bodyData map[string]interface{}
		if err := json.Unmarshal([]byte(*rec.Body), &bodyData); err != nil {
			outBody = rec.Body
			return outURL, outBody, nil
		}
		newBody := map[string]interface{}{}
		keys := jsonObjectKeyOrder(*rec.Body)
		if len(keys) == 0 {
			for k := range bodyData {
				keys = append(keys, k)
			}
		}
		for _, name := range keys {
			value := bodyData[name]
			key := "body." + name
			if omitSet[key] {
				continue
			}
			if raw, ok := values[key]; ok {
				if defs[key].Sensitive {
					if s, ok := raw.(string); ok && s == maskText {
						newBody[name] = value
						continue
					}
				}
				v, err := coerceValue(raw, value, defs[key].Type, name)
				if err != nil {
					return "", nil, err
				}
				newBody[name] = v
			} else {
				newBody[name] = value
			}
		}
		// compact JSON like Python separators=(',', ':')
		buf := &bytes.Buffer{}
		enc := json.NewEncoder(buf)
		enc.SetEscapeHTML(false)
		// encoding/json always has spaces removed if we use Marshal
		b, err := json.Marshal(newBody)
		if err != nil {
			return "", nil, err
		}
		s := string(b)
		outBody = &s
		_ = enc
	}
	return outURL, outBody, nil
}

func invokeWithParams(reqID int, values map[string]interface{}, omit []string, confirmWrite bool, timeout time.Duration) (map[string]any, error) {
	item, err := findItem(reqID)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, fmt.Errorf("没有这条记录")
	}
	rec, err := loadRecord(item)
	if err != nil {
		return nil, err
	}
	meta := endpointInfo(rec.URL)
	if meta.Writes && !confirmWrite {
		return nil, &permError{msg: fmt.Sprintf("#%d %s 会修改真实数据，需要确认后才能请求", reqID, meta.Title)}
	}
	rawURL, body, err := buildParamRequest(rec, values, omit)
	if err != nil {
		return nil, err
	}
	status, text, sendErr := sendRequest(rec.Method, rawURL, buildHeaders(rec, false), body, timeout)
	var errStr any
	original := readTextRel(rec.OriginalResponseFile)
	comparison := map[string]any{}
	if sendErr != nil {
		errStr = sendErr.Error()
		status = 0
		text = ""
		comparison = map[string]any{"same": false, "diffs": []string{"请求失败"}}
	} else {
		errStr = nil
		comparison = compareBodies(original, text)
	}
	sentBody := any(nil)
	if body != nil {
		sentBody = maskBody(*body, privateKeys)
	}
	result := map[string]any{
		"id": rec.ID, "method": rec.Method, "title": savedTitle(*item), "writesData": meta.Writes,
		"sentUrl": rawURL, "sentBody": sentBody, "capturedUrl": rec.URL,
		"status": status, "error": errStr,
		"response": maskBody(text, privateKeys),
		"originalResponse": maskBody(original, privateKeys),
		"comparison": comparison,
		"requestedAt": time.Now().Format(time.RFC3339),
	}
	outDir := filepath.Join(rootDir, "param-results")
	_ = os.MkdirAll(outDir, 0o755)
	stamp := time.Now().Format("20060102-150405")
	save := map[string]any{}
	for k, v := range result {
		if k != "originalResponse" {
			save[k] = v
		}
	}
	sb, _ := json.MarshalIndent(save, "", "  ")
	_ = os.WriteFile(filepath.Join(outDir, fmt.Sprintf("%s-%02d.json", stamp, rec.ID)), sb, 0o644)
	return result, nil
}

func listHistory() []map[string]any {
	base := filepath.Join(rootDir, "replay-results")
	entries, err := os.ReadDir(base)
	if err != nil {
		return []map[string]any{}
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && stampRE.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	runs := []map[string]any{}
	for _, name := range names {
		summaryPath := filepath.Join(base, name, "summary.json")
		summary := []any{}
		if b, err := os.ReadFile(summaryPath); err == nil {
			_ = json.Unmarshal(b, &summary)
		}
		runs = append(runs, map[string]any{"stamp": name, "count": len(summary), "summary": summary})
	}
	return runs
}

func loadHistory(stamp string) (map[string]any, error) {
	folder := filepath.Join(rootDir, "replay-results", stamp)
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		n := e.Name()
		if strings.HasSuffix(n, ".json") && n != "summary.json" {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	items := []any{}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(folder, n))
		if err != nil {
			continue
		}
		var obj any
		if json.Unmarshal(b, &obj) == nil {
			items = append(items, obj)
		}
	}
	return map[string]any{"stamp": stamp, "results": items}, nil
}

// silence unused import if any
var _ = bytes.MinRead
