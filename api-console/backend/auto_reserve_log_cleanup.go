package main

import (
	"log"
	"time"
)

// 自动预约日志定时清理。
// 规则：
//  1. 删除残留的无效日志「本轮搜索 N 条，无新的可预约活动」（这类日志已不再写入）。
//  2. 每个任务只保留最近 autoReserveMaxLogs 条日志。
// 只操作 auto_reserve_logs 表，不动报名记录、任务配置、登录身份、保存的请求等。
// 服务启动时清理一次，之后每 autoReserveLogCleanupInterval 清理一次。

const (
	autoReserveLogCleanupInterval = 24 * time.Hour
	autoReserveUselessLogLike     = "本轮搜索%条，无新的可预约活动"
)

type autoReserveLogCleanupResult struct {
	UselessDeleted int64
	TrimmedDeleted int64
	Vacuumed       bool
}

func (r autoReserveLogCleanupResult) deleted() int64 { return r.UselessDeleted + r.TrimmedDeleted }

// cleanupAutoReserveLogs 执行一次日志清理。
func cleanupAutoReserveLogs() (autoReserveLogCleanupResult, error) {
	var res autoReserveLogCleanupResult
	gdb := db()
	if gdb == nil {
		return res, nil
	}
	r1 := gdb.Where("message LIKE ?", autoReserveUselessLogLike).Delete(&DBAutoReserveLog{})
	if r1.Error != nil {
		return res, r1.Error
	}
	res.UselessDeleted = r1.RowsAffected

	var jobIDs []uint
	if err := gdb.Model(&DBAutoReserveLog{}).Distinct("job_id").Pluck("job_id", &jobIDs).Error; err != nil {
		return res, err
	}
	for _, jobID := range jobIDs {
		var ids []string
		if err := gdb.Model(&DBAutoReserveLog{}).Where("job_id = ?", jobID).
			Order("at desc, id desc").Offset(autoReserveMaxLogs).Pluck("id", &ids).Error; err != nil {
			return res, err
		}
		if len(ids) == 0 {
			continue
		}
		r2 := gdb.Where("job_id = ? AND id IN ?", jobID, ids).Delete(&DBAutoReserveLog{})
		if r2.Error != nil {
			return res, r2.Error
		}
		res.TrimmedDeleted += r2.RowsAffected
	}

	if gdb.Dialector.Name() == "sqlite" {
		v, err := reclaimSQLiteSpace(res.deleted() > 0)
		if err != nil {
			log.Printf("auto-reserve log cleanup: reclaim space: %v", err)
		}
		res.Vacuumed = v
	}
	return res, nil
}

// reclaimSQLiteSpace 在 SQLite 空闲页较多时执行 VACUUM 回收文件空间。
// 只在本次删了日志，或空闲页超过总页数一半且不少于 64 页时执行。
func reclaimSQLiteSpace(deleted bool) (bool, error) {
	gdb := db()
	var pageCount, freelist int64
	if err := gdb.Raw("PRAGMA page_count").Scan(&pageCount).Error; err != nil {
		return false, err
	}
	if err := gdb.Raw("PRAGMA freelist_count").Scan(&freelist).Error; err != nil {
		return false, err
	}
	manyFree := freelist >= 64 && freelist*2 > pageCount
	if !manyFree && !(deleted && freelist >= 64) {
		return false, nil
	}
	if err := gdb.Exec("PRAGMA wal_checkpoint(TRUNCATE)").Error; err != nil {
		return false, err
	}
	if err := gdb.Exec("VACUUM").Error; err != nil {
		return false, err
	}
	_ = gdb.Exec("PRAGMA wal_checkpoint(TRUNCATE)").Error
	return true, nil
}

func runAutoReserveLogCleanup(reason string) {
	res, err := cleanupAutoReserveLogs()
	if err != nil {
		log.Printf("auto-reserve log cleanup (%s) failed: %v", reason, err)
		return
	}
	log.Printf("auto-reserve log cleanup (%s): useless=%d trimmed=%d vacuumed=%v keep_per_job=%d",
		reason, res.UselessDeleted, res.TrimmedDeleted, res.Vacuumed, autoReserveMaxLogs)
}

// startAutoReserveLogCleanup 启动时清理一次，之后每天清理一次。
func startAutoReserveLogCleanup() {
	runAutoReserveLogCleanup("startup")
	go func() {
		t := time.NewTicker(autoReserveLogCleanupInterval)
		defer t.Stop()
		for range t.C {
			runAutoReserveLogCleanup("scheduled")
		}
	}()
}
