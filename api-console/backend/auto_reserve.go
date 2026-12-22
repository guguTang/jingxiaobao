package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 自动预约 HTTP：/api/auto-reserve/*
// 负责配置读写、启停、签字图上传、日志、从上次报名/家长信息预填、手动跑一轮。

func initAutoReserveLegacyUnused() {
	if err := arStore.load(); err != nil {
		log.Printf("auto-reserve load: %v", err)
	}
	arLoadActivities()
	arMonitor.ensureLoop()
}

func handleAutoReserveLegacyUnused(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/auto-reserve"), "/")
	switch path {
	case "", "status":
		if r.Method != http.MethodGet {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		cfg := arStore.getConfig()
		writeJSON(w, 200, map[string]any{
			"config":  cfg,
			"monitor": arMonitor.status(),
			"missing": arMissingConfig(cfg, false),
			"missingIfSign": arMissingConfig(cfg, true),
			"storageDir": autoReserveDir(),
		})
	case "config":
		handleAutoReserveConfig(w, r)
	case "start":
		handleAutoReserveStartStop(w, r, true)
	case "stop":
		handleAutoReserveStartStop(w, r, false)
	case "logs":
		handleAutoReserveLogs(w, r)
	case "run-once":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		go arMonitor.runOnce()
		writeJSON(w, 200, map[string]any{"ok": true, "message": "已触发一轮扫描"})
	case "signature":
		handleAutoReserveSignature(w, r)
	case "prefill":
		handleAutoReservePrefill(w, r)
	case "activities":
		handleAutoReserveActivities(w, r)
	case "activities/refresh":
		handleAutoReserveActivitiesRefresh(w, r)
	case "scan-orgs":
		handleAutoReserveScanOrgs(w, r)
	case "clear-done":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		_ = arStore.clearDoneOnly()
		writeJSON(w, 200, map[string]any{"ok": true})
	case "clear-logs":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		_ = arStore.clearLogs()
		writeJSON(w, 200, map[string]any{"ok": true})
	default:
		writeJSON(w, 404, map[string]any{"error": "没有这个地址"})
	}
}

func handleAutoReserveConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := arStore.getConfig()
		writeJSON(w, 200, map[string]any{"config": cfg, "missing": arMissingConfig(cfg, false), "missingIfSign": arMissingConfig(cfg, true)})
	case http.MethodPut, http.MethodPost:
		raw, err := io.ReadAll(io.LimitReader(r.Body, 1_000_000))
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": "读取失败"})
			return
		}
		var cfg AutoReserveConfig
		if err := json.Unmarshal(raw, &cfg); err != nil {
			writeJSON(w, 400, map[string]any{"error": "参数格式不对"})
			return
		}
		// 保留已有签字文件名（除非请求里带了）
		old := arStore.getConfig()
		if cfg.SignatureImageName == "" {
			cfg.SignatureImageName = old.SignatureImageName
		}
		if err := arStore.setConfig(cfg); err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		arMonitor.ensureLoop()
		writeJSON(w, 200, map[string]any{
			"ok": true,
			"config": arStore.getConfig(),
			"monitor": arMonitor.status(),
			"missing": arMissingConfig(arStore.getConfig(), false),
			"missingIfSign": arMissingConfig(arStore.getConfig(), true),
		})
	default:
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
	}
}

func handleAutoReserveStartStop(w http.ResponseWriter, r *http.Request, start bool) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	cfg := arStore.getConfig()
	if start {
		miss := arMissingConfig(cfg, false)
		if len(miss) > 0 {
			writeJSON(w, 400, map[string]any{"error": "缺关键配置，无法开始：" + strings.Join(miss, "、"), "missing": miss})
			return
		}
		cfg.Enabled = true
	} else {
		cfg.Enabled = false
	}
	if err := arStore.setConfig(cfg); err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	if start {
		arMonitor.ensureLoop()
	} else {
		arMonitor.forceStop()
	}
	writeJSON(w, 200, map[string]any{"ok": true, "config": arStore.getConfig(), "monitor": arMonitor.status()})
}

func handleAutoReserveLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	writeJSON(w, 200, map[string]any{"logs": arStore.listLogs(200), "done": arStore.doneSnapshot()})
}

func handleAutoReserveSignature(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		if !arStore.hasSignatureFile() {
			writeJSON(w, 404, map[string]any{"error": "还没有签字图片"})
			return
		}
		p := arStore.signaturePath()
		b, err := os.ReadFile(p)
		if err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(200)
		_, _ = w.Write(b)
	case http.MethodPost:
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeJSON(w, 400, map[string]any{"error": "读取上传失败"})
			return
		}
		f, hdr, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": "缺少 file"})
			return
		}
		defer f.Close()
		b, _ := io.ReadAll(io.LimitReader(f, 8<<20))
		// 接受常见图片，保存前统一转成 PNG
		pngBytes, err := arImageToPNG(b)
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		if err := autoReserveEnsureDir(); err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		name := autoReserveSignatureFile
		dest := filepath.Join(autoReserveDir(), name)
		if err := os.WriteFile(dest, pngBytes, 0o600); err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		cfg := arStore.getConfig()
		cfg.SignatureImageName = name
		_ = arStore.setConfig(cfg)
		_ = hdr
		writeJSON(w, 200, map[string]any{"ok": true, "signatureImageName": name, "size": len(pngBytes), "convertedToPng": !arIsPNG(b)})
	case http.MethodDelete:
		p := arStore.signaturePath()
		_ = os.Remove(p)
		cfg := arStore.getConfig()
		cfg.SignatureImageName = ""
		_ = arStore.setConfig(cfg)
		writeJSON(w, 200, map[string]any{"ok": true})
	default:
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
	}
}

// 从上次报名 + 家长信息拼出将使用的联系电话、地址、地区；不覆盖用户已填的姓名/身份。
func handleAutoReservePrefill(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	cfg := arStore.getConfig()
	out := map[string]any{
		"contactName":        cfg.ContactName,
		"parentIdentityList": cfg.ParentIdentityList,
		"contactPhone":       cfg.ContactPhone,
		"address":            cfg.Address,
		"district":           cfg.District,
		"provId":             cfg.ProvID,
		"cityId":             cfg.CityID,
		"areaId":             cfg.AreaID,
		"streetId":           cfg.StreetID,
		"sources":            map[string]string{},
	}
	sources := map[string]string{}

	// 上次报名
	if it, rec, err := findTemplateByPath("last/registration/info"); err == nil {
		status, text, sendErr := proxySaved(rec, "GET", rec.URL, nil, 20*time.Second)
		_ = it
		if sendErr == nil && status >= 200 && status < 300 {
			var parsed map[string]any
			if json.Unmarshal([]byte(text), &parsed) == nil {
				data := arMap(parsed["data"])
				if data != nil {
					if arAnyStr(out["contactPhone"]) == "" && arAnyStr(data["contactPhone"]) != "" {
						out["contactPhone"] = data["contactPhone"]
						sources["contactPhone"] = "上次报名"
					}
					if arAnyStr(out["address"]) == "" && arAnyStr(data["address"]) != "" {
						out["address"] = data["address"]
						sources["address"] = "上次报名"
					}
					if arAnyStr(out["district"]) == "" && arAnyStr(data["district"]) != "" {
						out["district"] = data["district"]
						sources["district"] = "上次报名"
					}
					for _, k := range []string{"provId", "cityId", "areaId", "streetId"} {
						if arAnyStr(out[k]) == "" && data[k] != nil && arAnyStr(data[k]) != "" {
							out[k] = data[k]
							sources[k] = "上次报名"
						}
					}
					if arAnyStr(out["contactName"]) == "" && arAnyStr(data["contactName"]) != "" {
						out["contactName"] = data["contactName"]
						sources["contactName"] = "上次报名"
					}
					if len(arList(out["parentIdentityList"])) == 0 {
						ids := []string{}
						for _, item := range arList(data["parentIdentityList"]) {
							if m := arMap(item); m != nil {
								if c := arAnyStr(m["code"]); c != "" {
									ids = append(ids, c)
								}
							} else if s := arAnyStr(item); s != "" {
								ids = append(ids, s)
							}
						}
						if len(ids) > 0 {
							out["parentIdentityList"] = ids
							sources["parentIdentityList"] = "上次报名"
						}
					}
				}
			}
		}
	}

	// 家长信息：身份默认
	if it, rec, err := findTemplatePreferID(29, "parent/get?"); err == nil {
		status, text, sendErr := proxySaved(rec, "GET", rec.URL, nil, 20*time.Second)
		_ = it
		if sendErr == nil && status >= 200 && status < 300 {
			var parsed map[string]any
			if json.Unmarshal([]byte(text), &parsed) == nil {
				data := arMap(parsed["data"])
				if data != nil {
					if arAnyStr(out["contactPhone"]) == "" && arAnyStr(data["contactPhone"]) != "" {
						out["contactPhone"] = data["contactPhone"]
						sources["contactPhone"] = "家长信息"
					}
					if arAnyStr(out["address"]) == "" && arAnyStr(data["address"]) != "" {
						out["address"] = data["address"]
						sources["address"] = "家长信息"
					}
					// 账号身份
					ids := arList(out["parentIdentityList"])
					if len(ids) == 0 {
						code := arAnyStr(data["identity"])
						if code != "" {
							out["parentIdentityList"] = []string{code}
							sources["parentIdentityList"] = "家长信息 identity"
						}
					}
					// 地区名称拼接
					if arAnyStr(out["district"]) == "" {
						parts := []string{}
						for _, k := range []string{"provName", "cityName", "areaName", "streetName"} {
							if s := arAnyStr(data[k]); s != "" {
								parts = append(parts, s)
							}
						}
						if len(parts) > 0 {
							out["district"] = strings.Join(parts, " ")
							sources["district"] = "家长信息"
						}
					}
					for _, pair := range [][2]string{{"provId", "provId"}, {"cityId", "cityId"}, {"areaId", "areaId"}, {"streetId", "streetId"}} {
						if arAnyStr(out[pair[0]]) == "" && data[pair[1]] != nil && arAnyStr(data[pair[1]]) != "" {
							out[pair[0]] = data[pair[1]]
							sources[pair[0]] = "家长信息"
						}
					}
				}
			}
		}
	}

	out["sources"] = sources
	// 展示用脱敏
	out["contactPhoneMasked"] = arMaskPhone(arAnyStr(out["contactPhone"]))
	out["addressMasked"] = arMaskAddress(arAnyStr(out["address"]))
	writeJSON(w, 200, out)
}

// 按当前区域扫描搜索结果，列出出现的园所 orgId/orgName，供配置勾选。
func handleAutoReserveScanOrgs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 100_000))
	var req struct {
		RegionPath []int  `json:"regionPath"`
		Keywords   string `json:"keywords"`
	}
	_ = json.Unmarshal(raw, &req)
	cfg := arStore.getConfig()
	cfg.RegionPath = req.RegionPath
	kw := strings.TrimSpace(req.Keywords)
	res, err := arSearchAllPages(cfg, kw)
	if err != nil {
		writeJSON(w, 502, map[string]any{"error": err.Error()})
		return
	}
	orgs := arCollectOrgs(res.Rows, kw)
	writeJSON(w, 200, map[string]any{
		"orgs": orgs, "rowCount": len(res.Rows), "total": res.Total,
		"pages": res.Pages, "truncated": res.Truncated, "keywords": kw,
	})
}

// 避免未使用导入
var _ = fmt.Sprintf
var _ = time.Now
