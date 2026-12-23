package main

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

// 自动预约 · 到点 20ms 快速扫描预约
//
// 之前的做法：每轮搜索结束后给即将开放的活动安排独立定时器，在「报名开始时间 + 1 秒」触发一次，
// 拉详情并尝试预约；详情仍显示「未到报名时间」时每 2 秒复查，最多 6 次。
// 问题：故意晚 1 秒；本机时钟比服务器慢时，「未到报名时间」是本地时间判断的，2 秒一次的复查会落后；
// 每次尝试都重新上传签字、OCR、拉宝宝列表，单次尝试就要好几秒。
//
// 现在：
//   - 发现监控范围内、尚未开始报名的活动后，安排定时器在「报名开始时间 - arOpenLead」启动快速扫描，
//     去掉原来晚 1 秒的缓冲。提前 arOpenLead 开始，是为了容忍本机时钟比服务器慢。
//   - 快速扫描开始前 arOpenPrepareAhead 先做准备：拉一次详情，需要签字的先上传签字并 OCR，
//     需要宝宝的先取宝宝列表，结果缓存起来。开放瞬间只拉详情并提交报名。
//   - 快速扫描里每次尝试串行：上一次返回后，若仍未成功且仍值得重试，等 20ms 再试；不会叠加并发请求。
//     本地仍判断「未到报名时间」时，只有进入「报名开始前 arOpenEarlySubmitLead」以内才真正提交报名，
//     更早只拉详情，不提交真实报名。
//   - 快速扫描期间的失败不计入熔断，也不被已有熔断挡住（包括提前或刚开放时被拒）。
//   - 快速扫描持续到「报名开始时间 + arOpenFastWindow」，之后交回普通轮询。
//   - 同一任务的同一活动同时只允许一次尝试（快速扫描和搜索轮次之间互斥）。
//   - 20ms 重试不逐次写日志：开始、准备完成、首次提交、结束各一条，其余最多每 5 秒一条进度。
//   - 普通轮询保留，用来发现新活动、刷新列表；停止监控取消定时；任务关闭、演练模式、已处理跳过都沿用。

const (
	// 报名开始前多久开始直接提交报名
	arOpenLead = 200 * time.Millisecond
	// 本地仍判断未到报名时间时，最早在报名开始前多久开始真正提交报名
	arOpenEarlySubmitLead = 500 * time.Millisecond
	// 快速扫描开始前多久做签字、宝宝等准备
	arOpenPrepareAhead = 30 * time.Second
	// 每次尝试返回后，到下一次尝试的间隔
	arOpenFastTick = 20 * time.Millisecond
	// 报名开始后快速扫描持续多久
	arOpenFastWindow = 1 * time.Minute
	// 快速扫描进度日志的最小间隔
	arOpenProgressLogEvery = 5 * time.Second
	// 准备结果的有效期
	arOpenPreparedTTL = 15 * time.Minute
	// 搜索结果里「刚开放但接口仍显示不在报名时间」的活动，交给快速扫描的时间范围
	arOpenDirectLateWindow = 10 * time.Minute
)

type arOpenTarget struct {
	ActivityID string
	Name       string
	OrgID      string
	OrgName    string
	StartMs    int64
	Tries      int
	Timer      *time.Timer
	PrepTimer  *time.Timer
	// 已结束（提交成功、已处理、不可约、扫描窗口结束）
	Finished bool
	// 已触发、正在快速扫描
	Firing bool
}

type arOpenScheduler struct {
	mu     sync.Mutex
	jobs   map[uint]map[string]*arOpenTarget
	active map[uint]bool
	// 每次启动监控换一个 done 通道，停止时关闭，用来打断快速扫描中的 20ms 等待
	done map[uint]chan struct{}
	// 每个任务最近一次已知的监控范围签名（账号、园所），变化时丢弃旧的待触发活动
	scope map[uint]string
}

var arOpens = &arOpenScheduler{jobs: map[uint]map[string]*arOpenTarget{}, active: map[uint]bool{}, done: map[uint]chan struct{}{}, scope: map[uint]string{}}

// 可在测试中替换，避免访问真实接口。
var (
	arOpenTryFunc = func(jobID uint, account string, cfg AutoReserveConfig, activityID, name, orgID, orgName string, o arTryOptions) string {
		return arTryReserveJobWithOptions(jobID, account, cfg, activityID, name, orgID, orgName, o)
	}
	arOpenLoadFunc = func(jobID uint) (*AutoReserveJobView, error) {
		v, _, err := getAutoReserveJob(jobID)
		return v, err
	}
	arOpenPrepareFunc = arOpenPrepareAndRecord
	arOpenLeadIn      = arOpenLead
	arOpenTickIn      = arOpenFastTick
	arOpenWindow      = arOpenFastWindow
	arOpenPrepareIn   = arOpenPrepareAhead
	arOpenEarlyLead   = arOpenEarlySubmitLead
)

func arOpenScopeSig(v *AutoReserveJobView) string {
	if v == nil {
		return ""
	}
	s := v.AccountName
	for _, o := range v.Orgs {
		s += "|" + o.OrgID
	}
	s += "|limits:" + v.peopleLimits().sig()
	return s
}

// start 监控循环开始时调用：允许安排定时器，并用上次快照预先安排。
func (s *arOpenScheduler) start(jobID uint) {
	s.mu.Lock()
	if !s.active[jobID] || s.done[jobID] == nil {
		s.done[jobID] = make(chan struct{})
	}
	s.active[jobID] = true
	s.mu.Unlock()
	view, err := arOpenLoadFunc(jobID)
	if err != nil || view == nil {
		return
	}
	s.mu.Lock()
	s.scope[jobID] = arOpenScopeSig(view)
	s.mu.Unlock()
	hints := arOpenHintsFromSnapshot(jobID, view, arFilterSnapshotByPeopleLimits(jobID, loadJobActivitySnapshot(jobID)), time.Now().UnixMilli())
	if n := s.schedule(jobID, hints, time.Now()); n > 0 {
		appendJobLog(jobID, AutoReserveLogEntry{Level: "info", Message: fmt.Sprintf("按上次活动列表预先安排 %d 个即将开放活动的到点快速扫描预约", n), DryRun: view.DryRun})
	}
}

// stop 监控循环结束（停止、配置关闭、任务删除）时调用：取消该任务全部待触发的定时器，并打断正在进行的快速扫描。
func (s *arOpenScheduler) stop(jobID uint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active[jobID] = false
	if ch := s.done[jobID]; ch != nil {
		close(ch)
		delete(s.done, jobID)
	}
	for _, t := range s.jobs[jobID] {
		if t.Timer != nil {
			t.Timer.Stop()
		}
		if t.PrepTimer != nil {
			t.PrepTimer.Stop()
		}
	}
	delete(s.jobs, jobID)
}

func arOpenHintsFromSnapshot(jobID uint, view *AutoReserveJobView, snap autoReserveActivitySnapshot, nowMs int64) []arOpenHint {
	orgSet := map[string]bool{}
	for _, o := range view.Orgs {
		if o.OrgID != "" {
			orgSet[o.OrgID] = true
		}
	}
	out := []arOpenHint{}
	for _, it := range snap.Items {
		if it.ActivityID == "" || it.RegistrationStartTime <= nowMs {
			continue
		}
		if len(orgSet) > 0 && !orgSet[it.OrgID] {
			continue
		}
		if it.ActivityStatus != "" && it.ActivityStatus != "0" {
			continue
		}
		if it.UserJoin != 0 || it.Processed || jobIsDone(jobID, it.ActivityID) {
			continue
		}
		out = append(out, arOpenHint{ActivityID: it.ActivityID, Name: it.ActivityName, OrgID: it.OrgID, OrgName: it.OrgName, StartMs: it.RegistrationStartTime})
	}
	return out
}

func (t *arOpenTarget) cancelTimers() {
	if t.Timer != nil {
		t.Timer.Stop()
	}
	if t.PrepTimer != nil {
		t.PrepTimer.Stop()
	}
}

// schedule 记录即将开放的活动并安排准备与快速扫描定时器，返回新安排的数量。
func (s *arOpenScheduler) schedule(jobID uint, hints []arOpenHint, now time.Time) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.active[jobID] {
		return 0
	}
	m := s.jobs[jobID]
	if m == nil {
		m = map[string]*arOpenTarget{}
		s.jobs[jobID] = m
	}
	added := 0
	for _, h := range hints {
		if h.ActivityID == "" || h.StartMs <= 0 {
			continue
		}
		if t := m[h.ActivityID]; t != nil {
			if t.StartMs == h.StartMs || t.Firing || t.Finished {
				continue
			}
			// 报名开始时间变了：重新安排
			t.cancelTimers()
			delete(m, h.ActivityID)
		}
		t := &arOpenTarget{ActivityID: h.ActivityID, Name: h.Name, OrgID: h.OrgID, OrgName: h.OrgName, StartMs: h.StartMs}
		m[h.ActivityID] = t
		start := time.UnixMilli(h.StartMs)
		d := start.Add(-arOpenLeadIn).Sub(now)
		if h.JustOpenedNotInRange || d < 0 {
			d = 0
		}
		id := h.ActivityID
		t.Timer = time.AfterFunc(d, func() { s.fire(jobID, id) })
		pd := start.Add(-arOpenLeadIn - arOpenPrepareIn).Sub(now)
		if pd < 0 {
			pd = 0
		}
		if pd < d || d == 0 {
			t.PrepTimer = time.AfterFunc(pd, func() { s.prepare(jobID, id) })
		}
		added++
	}
	return added
}

// reconcile 一轮搜索成功后调用：安排新发现的即将开放活动；取消已不在监控范围内、尚未触发的活动。
func (s *arOpenScheduler) reconcile(jobID uint, view *AutoReserveJobView, rows []map[string]any, hints []arOpenHint, now time.Time) {
	sig := arOpenScopeSig(view)
	s.mu.Lock()
	if old, ok := s.scope[jobID]; ok && old != sig {
		for id, t := range s.jobs[jobID] {
			if !t.Firing {
				t.cancelTimers()
			}
			delete(s.jobs[jobID], id)
		}
	}
	s.scope[jobID] = sig
	s.mu.Unlock()

	present := map[string]bool{}
	for _, row := range rows {
		dto := arMap(row["poiActivityDTO"])
		id := arAnyStr(dto["activityId"])
		if id == "" {
			id = arAnyStr(row["relationId"])
		}
		if id != "" {
			present[id] = true
		}
	}
	nowMs := now.UnixMilli()
	s.mu.Lock()
	for id, t := range s.jobs[jobID] {
		if !t.Firing && !t.Finished && t.StartMs > nowMs && !present[id] {
			t.cancelTimers()
			delete(s.jobs[jobID], id)
		}
	}
	s.mu.Unlock()
	if n := s.schedule(jobID, hints, now); n > 0 {
		dry := view != nil && view.DryRun
		appendJobLog(jobID, AutoReserveLogEntry{Level: "info", Message: fmt.Sprintf("已安排 %d 个即将开放活动：提前记录报名请求，报名开始前 %d 毫秒直接提交报名，失败后每 %d 毫秒重试，直到开始后 %d 秒（不等整轮搜索）", n, int(arOpenLeadIn.Milliseconds()), int(arOpenTickIn.Milliseconds()), int(arOpenWindow.Seconds())), DryRun: dry})
	}
}

func (s *arOpenScheduler) alive(jobID uint, activityID string, t *arOpenTarget) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active[jobID] && s.jobs[jobID][activityID] == t
}

// prepare 开放前准备：签字上传、OCR、宝宝列表提前做好。
func (s *arOpenScheduler) prepare(jobID uint, activityID string) {
	s.mu.Lock()
	t := s.jobs[jobID][activityID]
	active := s.active[jobID]
	var target arOpenTarget
	ok := active && t != nil && !t.Finished
	if ok {
		target = *t
	}
	s.mu.Unlock()
	if !ok {
		return
	}
	arOpenPrepareFunc(jobID, target)
}

// fire 启动某个活动的快速扫描（串行循环）。
func (s *arOpenScheduler) fire(jobID uint, activityID string) {
	s.mu.Lock()
	t := s.jobs[jobID][activityID]
	if !s.active[jobID] || t == nil || t.Finished || t.Firing {
		s.mu.Unlock()
		return
	}
	t.Firing = true
	done := s.done[jobID]
	s.mu.Unlock()

	s.fastLoop(jobID, t, done)

	s.mu.Lock()
	defer s.mu.Unlock()
	if cur := s.jobs[jobID][activityID]; cur == t {
		t.Firing = false
		t.Finished = true
	}
}

func (s *arOpenScheduler) fastLoop(jobID uint, t *arOpenTarget, done <-chan struct{}) {
	start := time.UnixMilli(t.StartMs)
	deadline := start.Add(arOpenWindow)
	loggedStart := false
	lastProgress := time.Now()
	attempts, submits := 0, 0
	lastOutcome := ""
	dry := false
	waiting := false      // 第一次按正式报名 waitingFlag=false
	formalFailed := false // 开始后正式报名失败过（且不是「尚未开始」）
	finish := func(reason string) {
		if loggedStart {
			appendJobLog(jobID, AutoReserveLogEntry{Level: "info", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName,
				Message: fmt.Sprintf("到点直接提交结束：%s（共提交 %d 次）", reason, submits), DryRun: dry})
		}
		arPreparedPayloadDrop(jobID, t.ActivityID)
	}
	for {
		if !s.alive(jobID, t.ActivityID, t) {
			finish("监控已停止或活动已取消")
			return
		}
		view, err := arOpenLoadFunc(jobID)
		if err != nil || view == nil || !view.Enabled {
			finish("任务已关闭")
			return
		}
		cfg := jobViewToConfig(*view)
		dry = cfg.DryRun
		if jobShouldSkip(jobID, t.ActivityID, cfg.DryRun) {
			finish("活动已处理")
			return
		}
		now := time.Now()
		if now.After(deadline) {
			finish("已到报名开始后的重试时限，交回普通轮询继续观察")
			return
		}
		if !loggedStart {
			loggedStart = true
			appendJobLog(jobID, AutoReserveLogEntry{Level: "info", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName,
				Message: fmt.Sprintf("到点直接提交开始：报名开始 %s，直接提交已记录的报名请求（不先拉详情），首次按正式报名，失败后 %d 毫秒重试，直到开始后 %d 秒；期间不用熔断", start.Format("01-02 15:04:05"), int(arOpenTickIn.Milliseconds()), int(arOpenWindow.Seconds())), DryRun: cfg.DryRun})
		}
		attempts++
		out := arTrySkipped
		if release, ok := arClaimActivity(jobID, t.ActivityID); ok {
			stall := time.AfterFunc(8*time.Second, func() {
				appendJobLog(jobID, AutoReserveLogEntry{Level: "warn", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName,
					Message: "到点直接提交仍在等待接口返回，尚未结束", DryRun: cfg.DryRun})
			})
			out = arOpenSubmitFunc(jobID, view.AccountName, cfg, *t, waiting)
			stall.Stop()
			release()
		}
		if out != arTrySkipped && out != arTryStop {
			submits++
		}
		switch out {
		case arTrySubmitted:
			finish("已提交成功")
			return
		case arTryClosed:
			finish("服务器表示已报名或不可再报")
			return
		case arTryStop:
			finish("报名请求无法准备（缺配置或签字不可用），交回普通轮询")
			return
		case arTryFull:
			if !waiting {
				waiting = true
				appendJobLog(jobID, AutoReserveLogEntry{Level: "info", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName,
					Message: "正式报名返回名额已满，改为候补提交并继续重试", DryRun: cfg.DryRun})
			}
		case arTryFailed:
			// 无法从返回文字可靠判断已满时：报名开始后正式报名失败，下一次改按候补提交一次，之后回到正式报名，交替尝试。
			if !waiting && !time.Now().Before(start) {
				formalFailed = true
				waiting = true
			} else if waiting && formalFailed {
				waiting = false
			}
		case arTryNotYet, arTryEarlyRejected:
			// 尚未开始：保持正式报名
			if waiting && formalFailed {
				waiting = false
			}
		}
		lastOutcome = out
		if time.Since(lastProgress) >= arOpenProgressLogEvery {
			lastProgress = time.Now()
			mode := "正式报名"
			if waiting {
				mode = "候补"
			}
			appendJobLog(jobID, AutoReserveLogEntry{Level: "info", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName,
				Message: fmt.Sprintf("到点直接提交进行中：已提交 %d 次，最近结果 %s，下次按%s，%d 毫秒后继续", submits, arTryOutcomeLabel(lastOutcome), mode, int(arOpenTickIn.Milliseconds())), DryRun: cfg.DryRun})
		}
		timer := time.NewTimer(arOpenTickIn)
		select {
		case <-done:
			timer.Stop()
			finish("监控已停止")
			return
		case <-timer.C:
		}
	}
}

func arTryOutcomeLabel(out string) string {
	switch out {
	case arTryNotYet:
		return "未到报名时间"
	case arTryEarlyRejected:
		return "提前或刚开放时提交被拒"
	case arTryEarlySubmitted:
		return "提前窗口内已提交"
	case arTryFailed:
		return "失败"
	case arTrySkipped:
		return "跳过（另一处正在处理等）"
	}
	return out
}

// 同一任务 + 活动的尝试互斥
var (
	arClaimMu sync.Mutex
	arClaims  = map[string]bool{}
)

func arClaimActivity(jobID uint, activityID string) (func(), bool) {
	key := fmt.Sprintf("%d:%s", jobID, activityID)
	arClaimMu.Lock()
	defer arClaimMu.Unlock()
	if arClaims[key] {
		return func() {}, false
	}
	arClaims[key] = true
	return func() {
		arClaimMu.Lock()
		delete(arClaims, key)
		arClaimMu.Unlock()
	}, true
}

// arCollectDirectLateHints 从搜索结果里找监控范围内、报名刚开始不久但接口仍显示不在报名时间内的活动。
func arCollectDirectLateHints(jobID uint, cfg AutoReserveConfig, rows []map[string]any, nowMs int64) []arOpenHint {
	orgSet := map[string]bool{}
	for _, o := range cfg.Orgs {
		if o.OrgID != "" {
			orgSet[o.OrgID] = true
		}
	}
	out := []arOpenHint{}
	seen := map[string]bool{}
	for _, row := range rows {
		orgID := arAnyStr(row["orgId"])
		if len(orgSet) > 0 && !orgSet[orgID] {
			continue
		}
		dto := arMap(row["poiActivityDTO"])
		if dto == nil {
			continue
		}
		id := arAnyStr(dto["activityId"])
		if id == "" {
			id = arAnyStr(row["relationId"])
		}
		if id == "" || seen[id] {
			continue
		}
		status, ok := arAnyInt(dto["activityStatus"])
		if !ok || status != 0 {
			continue
		}
		rs := arInt64(dto["registrationStartTime"])
		if rs <= 0 || rs > nowMs || nowMs-rs > arOpenDirectLateWindow.Milliseconds() {
			continue
		}
		if n, ok := arAnyInt(dto["timeInRegistrationRange"]); !(ok && n == 0) {
			continue
		}
		if n, ok := arAnyInt(dto["userJoin"]); ok && n != 0 {
			continue
		}
		if jobIsDone(jobID, id) {
			continue
		}
		seen[id] = true
		name := arAnyStr(dto["activityName"])
		out = append(out, arOpenHint{ActivityID: id, Name: name, OrgID: orgID, OrgName: arAnyStr(row["orgName"]), StartMs: rs, JustOpenedNotInRange: true})
	}
	return out
}

// ---- 开放前准备：缓存签字上传/OCR 结果和宝宝列表 ----

type arPreparedSig struct {
	URL string
	OCR any
	At  time.Time
}

type arPreparedBaby struct {
	IDs []any
	At  time.Time
}

var (
	arPreparedMu     sync.Mutex
	arPreparedSigs   = map[string]arPreparedSig{}
	arPreparedBabies = map[string]arPreparedBaby{}
)

func arPreparedSigKey(jobID uint, contactName string) string {
	return fmt.Sprintf("%d|%s", jobID, strings.TrimSpace(contactName))
}

func arPreparedBabyKey(jobID uint, activityID string) string {
	return fmt.Sprintf("%d|%s", jobID, activityID)
}

func arPreparedSigGet(jobID uint, contactName string) (string, any, bool) {
	arPreparedMu.Lock()
	defer arPreparedMu.Unlock()
	p, ok := arPreparedSigs[arPreparedSigKey(jobID, contactName)]
	if !ok || time.Since(p.At) > arOpenPreparedTTL || p.URL == "" {
		return "", nil, false
	}
	return p.URL, p.OCR, true
}

func arPreparedSigPut(jobID uint, contactName, url string, ocr any) {
	arPreparedMu.Lock()
	defer arPreparedMu.Unlock()
	arPreparedSigs[arPreparedSigKey(jobID, contactName)] = arPreparedSig{URL: url, OCR: ocr, At: time.Now()}
}

func arPreparedBabyGet(jobID uint, activityID string) ([]any, bool) {
	arPreparedMu.Lock()
	defer arPreparedMu.Unlock()
	p, ok := arPreparedBabies[arPreparedBabyKey(jobID, activityID)]
	if !ok || time.Since(p.At) > arOpenPreparedTTL || len(p.IDs) == 0 {
		return nil, false
	}
	return p.IDs, true
}

func arPreparedBabyPut(jobID uint, activityID string, ids []any) {
	arPreparedMu.Lock()
	defer arPreparedMu.Unlock()
	arPreparedBabies[arPreparedBabyKey(jobID, activityID)] = arPreparedBaby{IDs: ids, At: time.Now()}
}

// arOpenPrepare 在开放前拉一次详情；需要签字则提前上传签字并 OCR，需要宝宝则提前取宝宝列表。演练模式不上传。
func arOpenPrepare(jobID uint, t arOpenTarget) {
	view, err := arOpenLoadFunc(jobID)
	if err != nil || view == nil || !view.Enabled || view.DryRun {
		return
	}
	cfg := jobViewToConfig(*view)
	if jobShouldSkip(jobID, t.ActivityID, cfg.DryRun) {
		return
	}
	detail, err := arFetchDetailAsFn(t.ActivityID, view.AccountName)
	if err != nil {
		appendJobLog(jobID, AutoReserveLogEntry{Level: "warn", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName, Message: "开放前准备：拉详情失败，开放后再按原流程处理：" + err.Error()})
		return
	}
	notes := []string{}
	needSign := false
	for _, f := range arActivityAttachments(detail) {
		if arAttachmentSignType(f) == 1 {
			needSign = true
			break
		}
	}
	if needSign {
		if _, _, ok := arPreparedSigGet(jobID, cfg.ContactName); ok {
			notes = append(notes, "签字已准备")
		} else if u, ocr, err := arUploadAndOCRSignatureForJob(jobID, view.AccountName, cfg.ContactName, false); err != nil {
			notes = append(notes, "签字准备失败（开放后会再试）："+err.Error())
		} else {
			arPreparedSigPut(jobID, cfg.ContactName, u, ocr)
			notes = append(notes, "签字已提前上传并识别")
		}
	}
	if arNeedsBaby(detail) {
		if _, ok := arPreparedBabyGet(jobID, t.ActivityID); ok {
			notes = append(notes, "宝宝已准备")
		} else if babies, err := arFetchBabiesAs(arAnyStr(detail["id"]), arAnyStr(detail["suitableAge"]), view.AccountName); err != nil {
			notes = append(notes, "宝宝列表准备失败（开放后会再试）："+err.Error())
		} else if id, reason := arFirstSelectableBabyID(babies); id == nil {
			notes = append(notes, "宝宝列表暂无可选："+reason)
		} else {
			arPreparedBabyPut(jobID, t.ActivityID, []any{id})
			notes = append(notes, "宝宝已提前选定")
		}
	}
	if len(notes) == 0 {
		notes = append(notes, "无需签字和宝宝，开放后直接提交")
	}
	appendJobLog(jobID, AutoReserveLogEntry{Level: "info", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName,
		Message: "开放前准备完成：" + strings.Join(notes, "；")})
}
