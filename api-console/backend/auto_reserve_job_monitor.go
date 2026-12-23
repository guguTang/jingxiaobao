package main

import (
	"strings"
	"sync"
	"time"
)

// 多任务监控：每个启用的自动预约任务独立循环，使用该任务绑定的登录身份。

type jobLoop struct {
	stopCh    chan struct{}
	running   bool
	lastTick  string
	lastError string
	tickCount int
	// 下一次唤醒时间与原因（按间隔 / 对准最近报名开始 / 开放后复查）
	nextRunAt     string
	nextRunReason string
	nextRunDelay  float64
	// 每个即将开放活动的对准尝试次数，避免反复提前唤醒
	aimedTries map[string]int
}

type autoReserveJobMonitor struct {
	mu    sync.Mutex
	loops map[uint]*jobLoop
}

var arJobMonitor = &autoReserveJobMonitor{loops: map[uint]*jobLoop{}}

func (m *autoReserveJobMonitor) ensureAll() {
	if db() == nil {
		return
	}
	var rows []DBAutoReserveJob
	db().Select("id, enabled").Find(&rows)
	seen := map[uint]bool{}
	for _, r := range rows {
		seen[r.ID] = true
		m.ensureJob(r.ID)
	}
	m.mu.Lock()
	for id := range m.loops {
		if !seen[id] {
			if lp := m.loops[id]; lp != nil && lp.running {
				close(lp.stopCh)
				lp.running = false
			}
			delete(m.loops, id)
		}
	}
	m.mu.Unlock()
}

func (m *autoReserveJobMonitor) ensureJob(id uint) {
	var row DBAutoReserveJob
	if err := db().First(&row, "id = ?", id).Error; err != nil {
		m.stopJob(id)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	lp := m.loops[id]
	if lp == nil {
		lp = &jobLoop{}
		m.loops[id] = lp
	}
	if row.Enabled && !lp.running {
		lp.stopCh = make(chan struct{})
		lp.running = true
		go m.loop(id, lp.stopCh)
		return
	}
	if !row.Enabled && lp.running {
		close(lp.stopCh)
		lp.running = false
	}
}

func (m *autoReserveJobMonitor) stopJob(id uint) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if lp := m.loops[id]; lp != nil && lp.running {
		close(lp.stopCh)
		lp.running = false
	}
}

func (m *autoReserveJobMonitor) status(id uint) map[string]any {
	m.mu.Lock()
	lp := m.loops[id]
	running := false
	lastTick, lastError, nextRunAt, nextRunReason := "", "", "", ""
	tickCount := 0
	if lp != nil {
		running = lp.running
		lastTick = lp.lastTick
		lastError = lp.lastError
		tickCount = lp.tickCount
		nextRunAt = lp.nextRunAt
		nextRunReason = lp.nextRunReason
	}
	m.mu.Unlock()
	view, row, err := getAutoReserveJob(id)
	out := map[string]any{"jobId": id, "loopRunning": false}
	if err == nil && view != nil {
		out["enabled"] = view.Enabled
		out["dryRun"] = view.DryRun
		out["intervalSec"] = view.IntervalSeconds
		out["accountName"] = view.AccountName
		out["hasSignature"] = view.HasSignature
	}
	if row != nil {
		var doneCount int64
		db().Model(&DBAutoReserveDone{}).Where("job_id = ?", id).Count(&doneCount)
		out["doneCount"] = doneCount
	}
	if lp != nil {
		out["loopRunning"] = running
		out["lastTick"] = lastTick
		out["lastError"] = lastError
		out["tickCount"] = tickCount
		out["nextRunAt"] = nextRunAt
		out["nextRunReason"] = nextRunReason
	}
	return out
}

func (m *autoReserveJobMonitor) loop(jobID uint, stop <-chan struct{}) {
	appendJobLog(jobID, AutoReserveLogEntry{Level: "info", Message: "监控已开始"})
	arOpens.start(jobID)
	defer arOpens.stop(jobID)
	for {
		view, _, err := getAutoReserveJob(jobID)
		sec := 60
		if err == nil && view != nil && view.IntervalSeconds >= 15 {
			sec = view.IntervalSeconds
		}
		hints := m.runOnce(jobID)
		_ = hints
		m.mu.Lock()
		delay, reason := arNextPollDelay(time.Duration(sec) * time.Second)
		if lp := m.loops[jobID]; lp != nil {
			lp.nextRunAt = time.Now().Add(delay).Format("2006-01-02 15:04:05")
			lp.nextRunReason = reason
			lp.nextRunDelay = delay.Seconds()
		}
		m.mu.Unlock()
		timer := time.NewTimer(delay)
		select {
		case <-stop:
			timer.Stop()
			appendJobLog(jobID, AutoReserveLogEntry{Level: "info", Message: "监控已停止"})
			return
		case <-timer.C:
		}
		view2, _, err2 := getAutoReserveJob(jobID)
		if err2 != nil || view2 == nil || !view2.Enabled {
			m.mu.Lock()
			if lp := m.loops[jobID]; lp != nil {
				lp.running = false
			}
			m.mu.Unlock()
			appendJobLog(jobID, AutoReserveLogEntry{Level: "info", Message: "监控已停止（配置关闭）"})
			return
		}
	}
}

func (m *autoReserveJobMonitor) aimedTries(jobID uint) map[string]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	lp := m.loops[jobID]
	if lp == nil {
		return map[string]int{}
	}
	if lp.aimedTries == nil {
		lp.aimedTries = map[string]int{}
	}
	return lp.aimedTries
}

func (m *autoReserveJobMonitor) runOnce(jobID uint) []arOpenHint {
	m.mu.Lock()
	if lp := m.loops[jobID]; lp != nil {
		lp.lastTick = time.Now().Format("2006-01-02 15:04:05")
		lp.tickCount++
	}
	m.mu.Unlock()

	view, _, err := getAutoReserveJob(jobID)
	if err != nil || view == nil {
		return nil
	}
	cfg := jobViewToConfig(*view)
	account := view.AccountName
	miss := arMissingConfigForJob(cfg, false, view.HasSignature)
	if len(miss) > 0 {
		msg := "缺关键配置，跳过本轮：" + strings.Join(miss, "、")
		m.mu.Lock()
		if lp := m.loops[jobID]; lp != nil {
			lp.lastError = msg
		}
		m.mu.Unlock()
		appendJobLog(jobID, AutoReserveLogEntry{Level: "fail", Message: msg, DryRun: cfg.DryRun})
		return nil
	}
	rows, err := arSearchAllRowsAs(cfg, account)
	if err != nil {
		m.mu.Lock()
		if lp := m.loops[jobID]; lp != nil {
			lp.lastError = err.Error()
		}
		m.mu.Unlock()
		appendJobLog(jobID, AutoReserveLogEntry{Level: "fail", Message: "搜索失败：" + err.Error(), DryRun: cfg.DryRun})
		return nil
	}
	// 人员限制：不满足的活动不进活动列表、不安排到点提交、不尝试预约
	rows = arFilterRowsByPeopleLimits(cfg, account, jobID, rows)
	arRefreshActivityListForJob(jobID, cfg, rows)
	hints := arCollectOpenHints(jobID, cfg, rows, time.Now().UnixMilli())
	hints = append(hints, arCollectDirectLateHints(jobID, cfg, rows, time.Now().UnixMilli())...)
	arOpens.reconcile(jobID, view, rows, hints, time.Now())
	m.mu.Lock()
	if lp := m.loops[jobID]; lp != nil {
		lp.lastError = ""
	}
	m.mu.Unlock()

	orgSet := map[string]string{}
	for _, o := range cfg.Orgs {
		if o.OrgID != "" {
			orgSet[o.OrgID] = o.OrgName
		}
	}
	for _, row := range rows {
		orgID := arAnyStr(row["orgId"])
		orgName := arAnyStr(row["orgName"])
		if len(orgSet) > 0 {
			if _, ok := orgSet[orgID]; !ok {
				continue
			}
		}
		dto := arMap(row["poiActivityDTO"])
		if dto == nil {
			continue
		}
		activityID := arAnyStr(dto["activityId"])
		if activityID == "" {
			activityID = arAnyStr(row["relationId"])
		}
		if activityID == "" {
			continue
		}
		activityName := arAnyStr(dto["activityName"])
		if activityName == "" {
			activityName = arAnyStr(row["mapName"])
		}
		if n, ok := arAnyInt(dto["timeInRegistrationRange"]); ok && n == 0 {
			continue
		}
		if n, ok := arAnyInt(dto["userJoin"]); ok && n != 0 {
			continue
		}
		if jobShouldSkip(jobID, activityID, cfg.DryRun) {
			continue
		}
		if !cfg.DryRun && arBreakerSkip(jobID, activityID, time.Now()) {
			continue
		}
		release, ok := arClaimActivity(jobID, activityID)
		if !ok {
			// 到点直接预约正在处理该活动，本轮不再重复提交
			continue
		}
		appendJobLog(jobID, AutoReserveLogEntry{
			Level: "info", ActivityID: activityID, ActivityName: activityName,
			OrgID: orgID, OrgName: orgName, Message: "发现可关注活动，拉取详情并尝试预约", DryRun: cfg.DryRun,
		})
		arTryReserveJob(jobID, account, cfg, activityID, activityName, orgID, orgName)
		release()
	}
	// 本轮没有新的可预约活动时不记日志，避免无效日志刷屏
	return hints
}

func arMissingConfigForJob(cfg AutoReserveConfig, needSign, hasSig bool) []string {
	miss := []string{}
	if strings.TrimSpace(cfg.ContactName) == "" {
		miss = append(miss, "报名家长姓名")
	}
	if len(cfg.ParentIdentityList) == 0 {
		miss = append(miss, "参加活动的家长")
	}
	if needSign && !hasSig {
		miss = append(miss, "签字图片")
	}
	return miss
}
