package main

import (
	"fmt"
	"testing"
	"time"
)

func TestAutoReserveLogCleanup(t *testing.T) {
	arOpenTestDB(t)
	if err := db().AutoMigrate(&DBAutoReserveDone{}, &DBAutoReserveJob{}); err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-1000 * time.Hour)
	mk := func(id string, job uint, i int, msg string) {
		at := base.Add(time.Duration(i) * time.Minute)
		if err := db().Create(&DBAutoReserveLog{ID: id, JobID: job, At: at, AtText: "x", Level: "info", Message: msg}).Error; err != nil {
			t.Fatal(err)
		}
	}
	// 任务 1：150 条有用日志 + 20 条无效日志
	for i := 0; i < 150; i++ {
		mk(fmt.Sprintf("a%03d", i), 1, i, "监控已开始")
	}
	for i := 0; i < 20; i++ {
		mk(fmt.Sprintf("u%03d", i), 1, 200+i, "本轮搜索 30000 条，无新的可预约活动")
	}
	// 任务 2：10 条有用
	for i := 0; i < 10; i++ {
		mk(fmt.Sprintf("b%03d", i), 2, i, "报名成功：ok")
	}
	_ = db().Create(&DBAutoReserveDone{JobID: 1, ActivityID: "X", Status: "registered"}).Error
	_ = db().Create(&DBAutoReserveJob{ID: 1, Name: "t"}).Error

	res, err := cleanupAutoReserveLogs()
	if err != nil {
		t.Fatal(err)
	}
	if res.UselessDeleted != 20 {
		t.Fatalf("useless deleted=%d", res.UselessDeleted)
	}
	if res.TrimmedDeleted != 50 {
		t.Fatalf("trimmed deleted=%d", res.TrimmedDeleted)
	}
	count := func(job uint) int64 {
		var n int64
		db().Model(&DBAutoReserveLog{}).Where("job_id = ?", job).Count(&n)
		return n
	}
	if count(1) != int64(autoReserveMaxLogs) || count(2) != 10 {
		t.Fatalf("counts %d %d", count(1), count(2))
	}
	// 保留的是最近的：a000..a049 应被删
	var n int64
	db().Model(&DBAutoReserveLog{}).Where("id = ?", "a000").Count(&n)
	if n != 0 {
		t.Fatalf("oldest kept")
	}
	db().Model(&DBAutoReserveLog{}).Where("id = ?", "a149").Count(&n)
	if n != 1 {
		t.Fatalf("newest removed")
	}
	var done, jobs int64
	db().Model(&DBAutoReserveDone{}).Count(&done)
	db().Model(&DBAutoReserveJob{}).Count(&jobs)
	if done != 1 || jobs != 1 {
		t.Fatalf("other tables changed done=%d jobs=%d", done, jobs)
	}
	// 再清一次应无删除
	res2, err := cleanupAutoReserveLogs()
	if err != nil || res2.deleted() != 0 {
		t.Fatalf("second cleanup %+v %v", res2, err)
	}
}
