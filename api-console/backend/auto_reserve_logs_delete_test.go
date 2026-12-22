package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// 日志删除/清空：临时 SQLite，不碰真实数据库。
func TestJobLogDeleteAndClearScopedToJob(t *testing.T) {
	arOpenTestDB(t)
	if err := db().AutoMigrate(&DBAutoReserveJob{}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uint{1, 2} {
		if err := db().Create(&DBAutoReserveJob{ID: id, Name: "t"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	mk := func(id string, job uint) {
		if err := db().Create(&DBAutoReserveLog{ID: id, JobID: job, At: now, AtText: "x", Level: "info", Message: "m"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	mk("a1", 1)
	mk("a2", 1)
	mk("b1", 2)
	_ = db().Create(&DBAutoReserveDone{JobID: 1, ActivityID: "X", Status: "registered"}).Error

	call := func(method, path string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, nil)
		w := httptest.NewRecorder()
		handleAutoReserveJobs(w, req, splitRest(path))
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	count := func(job uint) int64 {
		var n int64
		db().Model(&DBAutoReserveLog{}).Where("job_id = ?", job).Count(&n)
		return n
	}

	// 用任务 2 的路径删任务 1 的日志：不应删除
	if code, _ := call(http.MethodDelete, "/api/auto-reserve/jobs/2/logs/a1"); code != 404 {
		t.Fatalf("cross-job delete code=%d", code)
	}
	if count(1) != 2 {
		t.Fatalf("cross-job delete removed a log")
	}
	if code, _ := call(http.MethodDelete, "/api/auto-reserve/jobs/1/logs/a1"); code != 200 {
		t.Fatalf("delete code=%d", code)
	}
	if count(1) != 1 || count(2) != 1 {
		t.Fatalf("after delete counts %d %d", count(1), count(2))
	}
	code, out := call(http.MethodGet, "/api/auto-reserve/jobs/1/logs")
	if code != 200 || out["total"].(float64) != 1 {
		t.Fatalf("list code=%d out=%v", code, out)
	}
	if code, _ := call(http.MethodPost, "/api/auto-reserve/jobs/1/clear-logs"); code != 200 {
		t.Fatalf("clear code=%d", code)
	}
	if count(1) != 0 || count(2) != 1 {
		t.Fatalf("after clear counts %d %d", count(1), count(2))
	}
	var done int64
	db().Model(&DBAutoReserveDone{}).Where("job_id = ?", 1).Count(&done)
	if done != 1 {
		t.Fatalf("clear logs touched done records")
	}
	if code, _ := call(http.MethodPost, "/api/auto-reserve/jobs/99/clear-logs"); code != 404 {
		t.Fatalf("missing job clear code=%d", code)
	}
}

func splitRest(path string) []string {
	p := path[len("/api/auto-reserve/jobs/"):]
	var out []string
	cur := ""
	for _, c := range p {
		if c == '/' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(c)
	}
	return append(out, cur)
}
