package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func initAutoReserve() {
	// 兼容：仍加载旧文件 store（迁移已把数据进库）；监控改为多任务。
	if err := arStore.load(); err != nil {
		log.Printf("auto-reserve legacy load: %v", err)
	}
	arLoadActivities()
	arJobMonitor.ensureAll()
}

func handleAutoReserve(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/auto-reserve"), "/")
	parts := strings.Split(path, "/")
	if path == "" || path == "status" {
		handleAutoReserveOverview(w, r)
		return
	}
	if parts[0] == "jobs" {
		handleAutoReserveJobs(w, r, parts[1:])
		return
	}
	if parts[0] == "account-defaults" {
		account := ""
		if len(parts) > 1 {
			account = parts[1]
		}
		if r.Method != http.MethodGet {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		writeJSON(w, 200, map[string]any{"defaults": latestJobDefaultsForAccount(account)})
		return
	}
	if parts[0] == "account-prefill" {
		handleAutoReserveAccountPrefill(w, r)
		return
	}
	if parts[0] == "profiles" {
		handleAutoReserveProfiles(w, r)
		return
	}
	// 旧单配置接口：转发到第一个任务或提示改用 jobs
	writeJSON(w, 404, map[string]any{"error": "请使用 /api/auto-reserve/jobs", "path": path})
}

func handleAutoReserveOverview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	jobs, err := listAutoReserveJobs(r.URL.Query().Get("account"))
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	monitors := []map[string]any{}
	enabled := 0
	for _, j := range jobs {
		st := arJobMonitor.status(j.ID)
		monitors = append(monitors, st)
		if j.Enabled {
			enabled++
		}
	}
	writeJSON(w, 200, map[string]any{
		"jobs": jobs, "monitors": monitors, "enabledCount": enabled,
		"db": map[string]any{"driver": envOr("JXB_DB_DRIVER", "sqlite"), "sqlitePath": dbSQLitePath()},
	})
}

func envOr(k, d string) string {
	if v := strings.TrimSpace(osGetenv(k)); v != "" {
		return v
	}
	return d
}

func osGetenv(k string) string {
	return strings.TrimSpace(lookupEnv(k))
}

func handleAutoReserveProfiles(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	var rows []DBAuthProfile
	db().Order("name asc").Find(&rows)
	list := []map[string]any{}
	for _, row := range rows {
		list = append(list, map[string]any{"name": row.Name, "note": row.Note})
	}
	if len(list) == 0 {
		// fallback files
		for _, s := range listAuthProfileSummaries() {
			list = append(list, map[string]any{"name": s.Name, "note": s.Note})
		}
	}
	writeJSON(w, 200, map[string]any{"profiles": list, "current": currentAuthProfileName()})
}

func handleAutoReserveJobs(w http.ResponseWriter, r *http.Request, rest []string) {
	if len(rest) == 0 || rest[0] == "" {
		switch r.Method {
		case http.MethodGet:
			jobs, err := listAutoReserveJobs(r.URL.Query().Get("account"))
			if err != nil {
				writeJSON(w, 500, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"jobs": jobs})
		case http.MethodPost:
			raw, _ := io.ReadAll(io.LimitReader(r.Body, 2_000_000))
			var v AutoReserveJobView
			if err := json.Unmarshal(raw, &v); err != nil {
				writeJSON(w, 400, map[string]any{"error": "参数格式不对"})
				return
			}
			job, err := createAutoReserveJob(v)
			if err != nil {
				writeJSON(w, 400, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "job": job})
		default:
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		}
		return
	}
	id64, err := strconv.ParseUint(rest[0], 10, 64)
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": "没有这个任务"})
		return
	}
	id := uint(id64)
	action := ""
	if len(rest) > 1 {
		action = rest[1]
	}
	if action == "" {
		switch r.Method {
		case http.MethodGet:
			job, _, err := getAutoReserveJob(id)
			if err != nil {
				writeJSON(w, 404, map[string]any{"error": "任务不存在"})
				return
			}
			writeJSON(w, 200, map[string]any{"job": job, "monitor": arJobMonitor.status(id), "missing": arMissingConfig(jobViewToConfig(*job), false), "missingIfSign": arMissingConfigForJob(jobViewToConfig(*job), true, job.HasSignature)})
		case http.MethodPut, http.MethodPost:
			raw, _ := io.ReadAll(io.LimitReader(r.Body, 2_000_000))
			var v AutoReserveJobView
			if err := json.Unmarshal(raw, &v); err != nil {
				writeJSON(w, 400, map[string]any{"error": "参数格式不对"})
				return
			}
			job, err := updateAutoReserveJob(id, v)
			if err != nil {
				writeJSON(w, 400, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "job": job, "monitor": arJobMonitor.status(id)})
		case http.MethodDelete:
			if err := deleteAutoReserveJob(id); err != nil {
				writeJSON(w, 500, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true})
		default:
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		}
		return
	}
	switch action {
	case "start":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		job, err := setJobEnabled(id, true)
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "job": job, "monitor": arJobMonitor.status(id)})
	case "stop":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		job, err := setJobEnabled(id, false)
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "job": job, "monitor": arJobMonitor.status(id)})
	case "run-once":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		go arJobMonitor.runOnce(id)
		writeJSON(w, 200, map[string]any{"ok": true, "message": "已触发一轮扫描"})
	case "logs":
		if _, _, err := getAutoReserveJob(id); err != nil {
			writeJSON(w, 404, map[string]any{"error": "任务不存在"})
			return
		}
		if len(rest) > 2 && rest[2] != "" {
			// DELETE /api/auto-reserve/jobs/{id}/logs/{logId}：删除该任务下的单条日志
			if r.Method != http.MethodDelete {
				writeJSON(w, 405, map[string]any{"error": "方法不允许"})
				return
			}
			logID, err := url.PathUnescape(rest[2])
			if err != nil {
				logID = rest[2]
			}
			n, err := deleteJobLog(id, logID)
			if err != nil {
				writeJSON(w, 500, map[string]any{"error": err.Error()})
				return
			}
			if n == 0 {
				writeJSON(w, 404, map[string]any{"error": "没有这条日志"})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "deleted": n})
			return
		}
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, 200, map[string]any{"logs": listJobLogs(id, 200), "total": jobLogCount(id)})
		case http.MethodDelete:
			// DELETE /api/auto-reserve/jobs/{id}/logs：清空该任务的日志
			n, err := clearJobLogs(id)
			if err != nil {
				writeJSON(w, 500, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "deleted": n})
		default:
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		}
	case "signature":
		handleJobSignature(w, r, id)
	case "activities":
		if len(rest) > 2 && rest[2] == "refresh" {
			if r.Method != http.MethodPost {
				writeJSON(w, 405, map[string]any{"error": "方法不允许"})
				return
			}
			job, _, err := getAutoReserveJob(id)
			if err != nil {
				writeJSON(w, 404, map[string]any{"error": "任务不存在"})
				return
			}
			cfg := jobViewToConfig(*job)
			rows, err := arSearchAllRowsAs(cfg, job.AccountName)
			if err != nil {
				writeJSON(w, 502, map[string]any{"error": "搜索失败：" + err.Error()})
				return
			}
			arRefreshActivityListForJob(id, cfg, arFilterRowsByPeopleLimits(cfg, job.AccountName, id, rows))
		}
		if r.Method != http.MethodGet && !(len(rest) > 2 && rest[2] == "refresh") {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		job, _, _ := getAutoReserveJob(id)
		hours := 24
		if job != nil {
			hours = arUpcomingHours(jobViewToConfig(*job))
		}
		snap := arFilterSnapshotByPeopleLimits(id, loadJobActivitySnapshot(id))
		arApplyBreakerLabels(id, &snap)
		writeJSON(w, 200, map[string]any{"snapshot": snap, "upcomingWindowHours": hours})
	case "scan-orgs":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		job, _, err := getAutoReserveJob(id)
		if err != nil {
			writeJSON(w, 404, map[string]any{"error": "任务不存在"})
			return
		}
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 1_000_000))
		var body struct {
			RegionPath []int  `json:"regionPath"`
			Keywords   string `json:"keywords"`
		}
		_ = json.Unmarshal(raw, &body)
		cfg := jobViewToConfig(*job)
		if len(body.RegionPath) > 0 {
			cfg.RegionPath = body.RegionPath
		}
		res, err := arSearchAllPagesAs(cfg, body.Keywords, job.AccountName)
		if err != nil {
			writeJSON(w, 502, map[string]any{"error": err.Error()})
			return
		}
		orgs := arCollectOrgsAt(res.Rows, body.Keywords, time.Now().UnixMilli(), arUpcomingHours(cfg))
		// 人员限制只过滤园所下的相关活动，园所本身仍列出，方便勾选监控
		arApplyPeopleLimitsToScanOrgs(cfg, job.AccountName, id, orgs)
		writeJSON(w, 200, map[string]any{
			"orgs": orgs, "rowCount": len(res.Rows), "total": res.Total,
			"pages": res.Pages, "truncated": res.Truncated, "keywords": body.Keywords,
		})
	case "prefill":
		if r.Method != http.MethodGet {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		job, _, err := getAutoReserveJob(id)
		if err != nil {
			writeJSON(w, 404, map[string]any{"error": "任务不存在"})
			return
		}
		account := strings.TrimSpace(r.URL.Query().Get("account"))
		if account == "" {
			account = job.AccountName
		}
		writeJSON(w, 200, arPrefillFromUserInfo(account))
	case "clear-logs":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		if _, _, err := getAutoReserveJob(id); err != nil {
			writeJSON(w, 404, map[string]any{"error": "任务不存在"})
			return
		}
		n, err := clearJobLogs(id)
		if err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "deleted": n})
	case "clear-done":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		db().Where("job_id = ?", id).Delete(&DBAutoReserveDone{})
		db().Where("job_id = ?", id).Delete(&DBAutoReserveDrySeen{})
		writeJSON(w, 200, map[string]any{"ok": true})
	default:
		writeJSON(w, 404, map[string]any{"error": "没有这个地址"})
	}
}

func handleJobSignature(w http.ResponseWriter, r *http.Request, id uint) {
	switch r.Method {
	case http.MethodGet:
		var row DBAutoReserveJob
		if err := db().First(&row, "id = ?", id).Error; err != nil || len(row.SignatureImage) == 0 {
			writeJSON(w, 404, map[string]any{"error": "没有签字图"})
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(200)
		_, _ = w.Write(row.SignatureImage)
	case http.MethodPost:
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeJSON(w, 400, map[string]any{"error": "上传失败"})
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": "缺少文件"})
			return
		}
		defer f.Close()
		raw, err := io.ReadAll(io.LimitReader(f, 8<<20))
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": "读取失败"})
			return
		}
		png, err := arImageToPNG(raw)
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		var row DBAutoReserveJob
		if err := db().First(&row, "id = ?", id).Error; err != nil {
			writeJSON(w, 404, map[string]any{"error": "任务不存在"})
			return
		}
		row.SignatureImage = png
		row.SignatureImageName = fmt.Sprintf("job-%d-signature.png", id)
		row.UpdatedAt = time.Now()
		if err := db().Save(&row).Error; err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "signatureImageName": row.SignatureImageName, "size": len(png)})
	case http.MethodDelete:
		db().Model(&DBAutoReserveJob{}).Where("id = ?", id).Updates(map[string]any{"signature_image": nil, "signature_image_name": "", "updated_at": time.Now()})
		writeJSON(w, 200, map[string]any{"ok": true})
	default:
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
	}
}
