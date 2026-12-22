package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type debugHeader struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Enabled *bool  `json:"enabled"`
}

type debugReq struct {
	ID           int           `json:"id"`
	Method       string        `json:"method"`
	URL          string        `json:"url"`
	Headers      []debugHeader `json:"headers"`
	Body         *string       `json:"body"`
	ConfirmWrite bool          `json:"confirmWrite"`
}

func handleDebug(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 2_000_000))
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": "读取失败"})
		return
	}
	var req debugReq
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSON(w, 400, map[string]any{"error": "请求格式不对"})
		return
	}
	result, err := runDebug(req, 20*time.Second)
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

func restoreMasked(submitted, original any) any {
	switch s := submitted.(type) {
	case string:
		if s == maskText {
			if original != nil {
				return original
			}
		}
		return s
	case map[string]any:
		origMap, _ := original.(map[string]any)
		out := map[string]any{}
		for k, v := range s {
			var ov any
			if origMap != nil {
				ov = origMap[k]
			}
			out[k] = restoreMasked(v, ov)
		}
		return out
	case []any:
		origArr, _ := original.([]any)
		out := make([]any, len(s))
		for i, v := range s {
			var ov any
			if i < len(origArr) {
				ov = origArr[i]
			}
			out[i] = restoreMasked(v, ov)
		}
		return out
	default:
		return submitted
	}
}

func restoreBody(submitted string, original *string) string {
	if submitted == "" || original == nil || *original == "" {
		return submitted
	}
	var sub any
	if err := json.Unmarshal([]byte(submitted), &sub); err != nil {
		if strings.Contains(submitted, maskText) {
			return *original
		}
		return submitted
	}
	var orig any
	if err := json.Unmarshal([]byte(*original), &orig); err != nil {
		return submitted
	}
	restored := restoreMasked(sub, orig)
	b, err := json.Marshal(restored)
	if err != nil {
		return submitted
	}
	return string(b)
}

func runDebug(req debugReq, timeout time.Duration) (map[string]any, error) {
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = "GET"
	}
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
	default:
		return nil, fmt.Errorf("不支持的方法 %s", method)
	}
	parsed, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("地址无效")
	}

	var rec *Record
	if req.ID > 0 {
		item, err := findItem(req.ID)
		if err != nil {
			return nil, err
		}
		if item == nil {
			return nil, fmt.Errorf("没有这条记录")
		}
		rec, err = loadRecord(item)
		if err != nil {
			return nil, err
		}
	}

	meta := endpointInfo(parsed.String())
	if meta.Writes && !req.ConfirmWrite {
		title := meta.Title
		if title == "" {
			title = parsed.Path
		}
		return nil, &permError{msg: title + " 会修改真实数据，需要确认后才能请求"}
	}

	origHeaders := map[string]string{}
	origHost := ""
	if rec != nil {
		for _, h := range rec.Headers {
			origHeaders[strings.ToLower(h.Name)] = h.Value
		}
		if p, err := url.Parse(rec.URL); err == nil {
			origHost = p.Host
		}
	}
	dropAuth := rec == nil || (origHost != "" && parsed.Host != origHost)

	headers := http.Header{}
	dropped := false
	for _, h := range req.Headers {
		name := strings.TrimSpace(h.Name)
		if name == "" {
			continue
		}
		if h.Enabled != nil && !*h.Enabled {
			continue
		}
		low := strings.ToLower(name)
		if skipHeaders[low] {
			continue
		}
		value := h.Value
		secret := secretHeaders[low]
		if secret && (value == "" || value == maskText) {
			if dropAuth {
				dropped = true
				continue
			}
			if orig, ok := origHeaders[low]; ok {
				value = orig
			} else {
				continue
			}
		}
		if secret && dropAuth && (h.Value == "" || h.Value == maskText) {
			dropped = true
			continue
		}
		headers.Set(name, value)
	}

	var body *string
	if req.Body != nil {
		text := *req.Body
		if rec != nil {
			text = restoreBody(text, rec.Body)
		}
		body = &text
	}

	start := time.Now()
	status, text, respHeaders, sendErr := sendRequestDetailed(method, parsed.String(), headers, body, timeout)
	elapsed := time.Since(start).Milliseconds()

	var errStr any
	if sendErr != nil {
		errStr = sendErr.Error()
		status = 0
		text = ""
	}
	headerRows := []map[string]any{}
	for name, vals := range respHeaders {
		value := strings.Join(vals, ", ")
		headerRows = append(headerRows, map[string]any{"name": name, "value": value})
	}
	sentBody := any(nil)
	if body != nil {
		sentBody = maskBody(*body, privateKeys)
	}
	return map[string]any{
		"id":          req.ID,
		"method":      method,
		"sentUrl":     parsed.String(),
		"sentBody":    sentBody,
		"status":      status,
		"error":       errStr,
		"elapsedMs":   elapsed,
		"size":        len(text),
		"response":    maskBody(text, privateKeys),
		"headers":     headerRows,
		"droppedAuth": dropped,
		"writesData":  meta.Writes,
		"title":       meta.Title,
		"requestedAt": time.Now().Format(time.RFC3339),
	}, nil
}

func sendRequestDetailed(method, rawURL string, headers http.Header, body *string, timeout time.Duration) (int, string, http.Header, error) {
	var bodyReader io.Reader
	if body != nil && *body != "" && method != "GET" && method != "HEAD" {
		bodyReader = strings.NewReader(*body)
	}
	req, err := http.NewRequest(method, rawURL, bodyReader)
	if err != nil {
		return 0, "", nil, err
	}
	for k, vals := range headers {
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}
	resp, err := directClient(timeout).Do(req)
	if err != nil {
		return 0, "", nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, "", resp.Header, err
	}
	return resp.StatusCode, string(raw), resp.Header, nil
}
