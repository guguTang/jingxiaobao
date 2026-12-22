package main

import (
	"fmt"
	"sync"
	"time"
)

// 报名失败熔断（按任务 + 活动）：
//   - 同一活动连续 3 次提交报名失败后熔断，暂停该活动的报名（不上传签字、不提交报名）。
//   - 退避：第 1 次熔断等 2 分钟，第 2 次等 5 分钟，之后每次等 15 分钟，到点后允许探测 1 次。
//   - 探测成功或报名成功：清除该活动的熔断状态。
//   - 探测失败则进入下一次退避；累计 6 次熔断后停止探测，直到用户重新保存或重新开始该任务。
//   - 状态保存在 auto_reserve_breakers 表，后端重启不会丢失。

const arBreakerFailThreshold = 3
const arBreakerMaxCycles = 6

var arBreakerBackoffs = []time.Duration{2 * time.Minute, 5 * time.Minute, 15 * time.Minute}

type DBAutoReserveBreaker struct {
	JobID               uint   `gorm:"primaryKey;autoIncrement:false"`
	ActivityID          string `gorm:"primaryKey;size:64"`
	ActivityName        string `gorm:"size:512"`
	ConsecutiveFailures int
	OpenCycles          int
	OpenedUntil         time.Time
	Stopped             bool
	UpdatedAt           time.Time
}

func (DBAutoReserveBreaker) TableName() string { return "auto_reserve_breakers" }

var arBreakerMu sync.Mutex

func arBreakerBackoff(cycles int) time.Duration {
	if cycles < 1 {
		cycles = 1
	}
	if cycles > len(arBreakerBackoffs) {
		cycles = len(arBreakerBackoffs)
	}
	return arBreakerBackoffs[cycles-1]
}

// arBreakerBlocked 判断当前是否应跳过该活动的报名。
func arBreakerBlocked(b DBAutoReserveBreaker, now time.Time) bool {
	if b.Stopped {
		return true
	}
	return b.OpenCycles > 0 && now.Before(b.OpenedUntil)
}

// arBreakerApplyFailure 记录一次提交报名失败，返回新状态和事件：""、"open"、"reopen"、"stop"。纯函数，便于测试。
func arBreakerApplyFailure(b DBAutoReserveBreaker, now time.Time) (DBAutoReserveBreaker, string) {
	b.ConsecutiveFailures++
	b.UpdatedAt = now
	if b.OpenCycles == 0 {
		if b.ConsecutiveFailures < arBreakerFailThreshold {
			return b, ""
		}
		b.OpenCycles = 1
		b.OpenedUntil = now.Add(arBreakerBackoff(1))
		return b, "open"
	}
	// 熔断后的探测失败
	b.OpenCycles++
	if b.OpenCycles >= arBreakerMaxCycles {
		b.Stopped = true
		b.OpenedUntil = time.Time{}
		return b, "stop"
	}
	b.OpenedUntil = now.Add(arBreakerBackoff(b.OpenCycles))
	return b, "reopen"
}

func arBreakerLoad(jobID uint, activityID string) (DBAutoReserveBreaker, bool) {
	if db() == nil {
		return DBAutoReserveBreaker{}, false
	}
	var b DBAutoReserveBreaker
	if err := db().First(&b, "job_id = ? AND activity_id = ?", jobID, activityID).Error; err != nil {
		return DBAutoReserveBreaker{}, false
	}
	return b, true
}

// arBreakerSkip 在尝试报名前调用。返回 true 表示熔断中，应跳过签字上传和报名提交。
func arBreakerSkip(jobID uint, activityID string, now time.Time) bool {
	arBreakerMu.Lock()
	defer arBreakerMu.Unlock()
	b, ok := arBreakerLoad(jobID, activityID)
	if !ok {
		return false
	}
	return arBreakerBlocked(b, now)
}

func arBreakerRecordFailure(jobID uint, activityID, activityName, orgID, orgName, reason string, dryRun bool) {
	arBreakerMu.Lock()
	defer arBreakerMu.Unlock()
	if db() == nil {
		return
	}
	now := time.Now()
	b, ok := arBreakerLoad(jobID, activityID)
	if !ok {
		b = DBAutoReserveBreaker{JobID: jobID, ActivityID: activityID}
	}
	b.ActivityName = activityName
	nb, ev := arBreakerApplyFailure(b, now)
	_ = db().Save(&nb).Error
	var msg string
	switch ev {
	case "open":
		msg = fmt.Sprintf("熔断暂停：连续 %d 次报名失败（最近：%s），暂停该活动报名，%s 后再探测一次", nb.ConsecutiveFailures, reason, nb.OpenedUntil.Format("15:04:05"))
	case "reopen":
		msg = fmt.Sprintf("熔断暂停：探测仍失败（最近：%s），第 %d 次熔断，%s 后再探测一次", reason, nb.OpenCycles, nb.OpenedUntil.Format("15:04:05"))
	case "stop":
		msg = fmt.Sprintf("熔断停止：已累计 %d 次熔断且探测仍失败（最近：%s），不再探测该活动，直到重新保存或重新开始此任务", nb.OpenCycles, reason)
	}
	if msg != "" {
		appendJobLog(jobID, AutoReserveLogEntry{Level: "warn", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Message: msg, DryRun: dryRun})
	}
}

func arBreakerRecordSuccess(jobID uint, activityID string) {
	arBreakerMu.Lock()
	defer arBreakerMu.Unlock()
	if db() == nil {
		return
	}
	db().Where("job_id = ? AND activity_id = ?", jobID, activityID).Delete(&DBAutoReserveBreaker{})
}

// arBreakerResetJob 用户保存或重新开始任务时清除该任务的全部熔断状态。
func arBreakerResetJob(jobID uint, why string) {
	arBreakerMu.Lock()
	defer arBreakerMu.Unlock()
	if db() == nil {
		return
	}
	var n int64
	db().Model(&DBAutoReserveBreaker{}).Where("job_id = ?", jobID).Count(&n)
	if n == 0 {
		return
	}
	db().Where("job_id = ?", jobID).Delete(&DBAutoReserveBreaker{})
	appendJobLog(jobID, AutoReserveLogEntry{Level: "info", Message: fmt.Sprintf("%s，已清除 %d 个活动的熔断暂停状态", why, n)})
}

// arBreakerLabel 给活动卡片用的简短状态文字；未熔断返回空。
func arBreakerLabel(jobID uint, activityID string, now time.Time) string {
	b, ok := arBreakerLoad(jobID, activityID)
	if !ok || !arBreakerBlocked(b, now) {
		return ""
	}
	if b.Stopped {
		return "熔断停止，重新保存或开始任务后恢复"
	}
	return "熔断暂停至 " + b.OpenedUntil.Format("15:04:05")
}

// arApplyBreakerLabels 读取活动列表时，给熔断中的活动加上提示文字。
func arApplyBreakerLabels(jobID uint, snap *autoReserveActivitySnapshot) {
	if snap == nil {
		return
	}
	now := time.Now()
	for i := range snap.Items {
		if snap.Items[i].Processed {
			snap.Items[i].Breaker = ""
			continue
		}
		snap.Items[i].Breaker = arBreakerLabel(jobID, snap.Items[i].ActivityID, now)
	}
}
