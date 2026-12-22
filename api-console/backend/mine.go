package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// 「我的」模块：复用已保存请求作为模板，登录头按当前选中的登录身份覆盖（applyAuthProfileToHeaders）。
// 优先使用指定编号的已保存请求；编号不存在或路径不匹配时，退回按路径片段匹配。

func findTemplatePreferID(id int, frag string) (*IndexItem, *Record, error) {
	idx, err := loadIndex()
	if err == nil {
		for i := range idx.Requests {
			it := &idx.Requests[i]
			if it.ID == id && strings.Contains(strings.ToLower(it.URL), strings.ToLower(frag)) {
				rec, err := loadRecord(it)
				if err != nil {
					return nil, nil, err
				}
				return it, rec, nil
			}
		}
	}
	return findTemplateByPath(frag)
}

func mineProxyGet(w http.ResponseWriter, r *http.Request, id int, frag string, mutate func(q url.Values)) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	it, rec, err := findTemplatePreferID(id, frag)
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": err.Error()})
		return
	}
	rawURL := rec.URL
	if mutate != nil {
		u, err := url.Parse(rec.URL)
		if err != nil {
			writeJSON(w, 500, map[string]any{"error": "模板地址无效"})
			return
		}
		q := u.Query()
		mutate(q)
		u.RawQuery = q.Encode()
		rawURL = u.String()
	}
	status, text, sendErr := proxySaved(rec, "GET", rawURL, nil, 20*time.Second)
	if sendErr != nil {
		writeJSON(w, 502, map[string]any{"error": sendErr.Error(), "templateId": it.ID})
		return
	}
	var parsed any
	out := map[string]any{"templateId": it.ID, "httpStatus": status}
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		out["raw"] = text
	} else {
		out["response"] = parsed
	}
	writeJSON(w, 200, out)
}

func handleMine(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/mine"), "/")
	switch path {
	case "parentStatus":
		// #30 GET parent/getStatus
		mineProxyGet(w, r, 30, "parent/getStatus", nil)
	case "parentInfo":
		// #29 GET parent/get（路径以 ? 结尾判断，避免匹配到 parent/getStatus）
		mineProxyGet(w, r, 29, "parent/get?", nil)
	case "activities":
		// #31 GET activity/getMyActivities。小程序「我的活动」页按 status 查询参数过滤：
		// 不传=全部活动，0=待参与，1=已参与，2=候补活动。
		st := strings.TrimSpace(r.URL.Query().Get("status"))
		mineProxyGet(w, r, 31, "activity/getMyActivities", func(q url.Values) {
			if st == "" {
				q.Del("status")
				return
			}
			if n, err := strconv.Atoi(st); err == nil && n >= 0 && n <= 9 {
				q.Set("status", strconv.Itoa(n))
			}
		})
	default:
		writeJSON(w, 404, map[string]any{"error": "没有这个地址"})
	}
}
