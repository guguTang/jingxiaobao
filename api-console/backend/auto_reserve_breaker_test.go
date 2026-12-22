package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 熔断逻辑验证：只用临时 SQLite，不访问真实报名接口。

func TestBreakerDecisionSequence(t *testing.T) {
	t0 := time.Date(2026, 12, 17, 23, 0, 0, 0, time.Local)
	b := DBAutoReserveBreaker{JobID: 2, ActivityID: "A"}
	var ev string
	b, ev = arBreakerApplyFailure(b, t0)
	if ev != "" || arBreakerBlocked(b, t0) {
		t.Fatalf("第 1 次失败不应熔断: %+v %s", b, ev)
	}
	b, ev = arBreakerApplyFailure(b, t0)
	if ev != "" || arBreakerBlocked(b, t0) {
		t.Fatalf("第 2 次失败不应熔断: %+v %s", b, ev)
	}
	b, ev = arBreakerApplyFailure(b, t0)
	if ev != "open" || b.OpenCycles != 1 {
		t.Fatalf("第 3 次失败应熔断: %+v %s", b, ev)
	}
	if !arBreakerBlocked(b, t0.Add(119*time.Second)) {
		t.Fatal("2 分钟内应暂停")
	}
	if arBreakerBlocked(b, t0.Add(2*time.Minute)) {
		t.Fatal("2 分钟后应允许探测")
	}
	// 探测失败 -> 5 分钟
	t1 := t0.Add(2 * time.Minute)
	b, ev = arBreakerApplyFailure(b, t1)
	if ev != "reopen" || b.OpenCycles != 2 || !b.OpenedUntil.Equal(t1.Add(5*time.Minute)) {
		t.Fatalf("第 2 次熔断应等 5 分钟: %+v %s", b, ev)
	}
	// 再失败 -> 15 分钟，之后一直 15 分钟
	t2 := t1.Add(5 * time.Minute)
	b, ev = arBreakerApplyFailure(b, t2)
	if ev != "reopen" || b.OpenCycles != 3 || !b.OpenedUntil.Equal(t2.Add(15*time.Minute)) {
		t.Fatalf("第 3 次熔断应等 15 分钟: %+v %s", b, ev)
	}
	t3 := t2.Add(15 * time.Minute)
	b, ev = arBreakerApplyFailure(b, t3)
	t4 := t3.Add(15 * time.Minute)
	b, ev = arBreakerApplyFailure(b, t4)
	if ev != "reopen" || b.OpenCycles != 5 || !b.OpenedUntil.Equal(t4.Add(15*time.Minute)) || b.Stopped {
		t.Fatalf("第 5 次熔断应仍等 15 分钟: %+v %s", b, ev)
	}
	t5 := t4.Add(15 * time.Minute)
	b, ev = arBreakerApplyFailure(b, t5)
	if ev != "stop" || !b.Stopped {
		t.Fatalf("第 6 次熔断应停止探测: %+v %s", b, ev)
	}
	if !arBreakerBlocked(b, t5.Add(24*time.Hour)) {
		t.Fatal("停止后应一直跳过")
	}
}

func arBreakerTestDB(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "t.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.AutoMigrate(&DBAutoReserveBreaker{}, &DBAutoReserveLog{}, &DBAutoReserveDone{}); err != nil {
		t.Fatal(err)
	}
	appDBMu.Lock()
	old := appDB
	appDB = gdb
	appDBMu.Unlock()
	t.Cleanup(func() {
		appDBMu.Lock()
		appDB = old
		appDBMu.Unlock()
		if sqlDB, err := gdb.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
}

func TestBreakerPersistenceAndIsolation(t *testing.T) {
	arBreakerTestDB(t)
	for i := 0; i < 3; i++ {
		arBreakerRecordFailure(2, "A", "活动A", "", "", "报名失败 HTTP 400 code=400", false)
	}
	now := time.Now()
	if !arBreakerSkip(2, "A", now) {
		t.Fatal("活动 A 连续 3 次失败后应跳过")
	}
	if arBreakerSkip(2, "B", now) {
		t.Fatal("同任务其他活动不应受影响")
	}
	if arBreakerSkip(3, "A", now) {
		t.Fatal("其他任务不应受影响")
	}
	// 模拟后端重启：重新从库里读
	b, ok := arBreakerLoad(2, "A")
	if !ok || b.OpenCycles != 1 || b.ConsecutiveFailures != 3 {
		t.Fatalf("熔断状态应已持久化: %+v %v", b, ok)
	}
	if arBreakerLabel(2, "A", now) == "" {
		t.Fatal("熔断中应有活动卡片提示")
	}
	var logs []DBAutoReserveLog
	db().Where("job_id = ?", 2).Find(&logs)
	if len(logs) != 1 {
		t.Fatalf("熔断时应只写一条日志，实际 %d", len(logs))
	}
	// 暂停期间反复检查不新增日志
	for i := 0; i < 5; i++ {
		arBreakerSkip(2, "A", now)
	}
	db().Where("job_id = ?", 2).Find(&logs)
	if len(logs) != 1 {
		t.Fatalf("暂停期间不应重复写日志，实际 %d", len(logs))
	}
	// 成功清除
	arBreakerRecordSuccess(2, "A")
	if arBreakerSkip(2, "A", now) {
		t.Fatal("成功后应清除熔断")
	}
	// 用户重新开始任务清除
	for i := 0; i < 3; i++ {
		arBreakerRecordFailure(2, "C", "活动C", "", "", "x", false)
	}
	arBreakerResetJob(2, "任务已重新开始")
	if arBreakerSkip(2, "C", now) {
		t.Fatal("重新开始任务后应清除熔断")
	}
	// 已报名成功的活动：done 记录存在即跳过
	jobMarkDone(2, "43202", "registered")
	if !jobShouldSkip(2, "43202", false) || !jobIsDone(2, "43202") {
		t.Fatal("已成功活动应被跳过")
	}
}
