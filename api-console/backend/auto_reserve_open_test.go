package main

import (
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 到点快速扫描预约的验证：临时 SQLite + 替换掉真正的预约函数和准备函数，不访问任何真实接口。

func arOpenTestDB(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "t.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.AutoMigrate(&DBAutoReserveJob{}, &DBAutoReserveJobOrg{}, &DBAutoReserveBreaker{}, &DBAutoReserveLog{}, &DBAutoReserveDone{}, &DBAutoReserveDrySeen{}, &DBAutoReserveActivity{}); err != nil {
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

type arOpenCall struct {
	jobID      uint
	activityID string
	dryRun     bool
	at         time.Time
	waiting    bool
}

type arOpenRecorder struct {
	mu    sync.Mutex
	calls []arOpenCall
	// 按调用次序决定结果；为空时用 decide；都没有则返回 arTrySubmitted
	results               []string
	decide                func(c arOpenCall, n int) string
	delay                 time.Duration
	inflight, maxInflight int
	prepared              int
}

func (r *arOpenRecorder) fn(jobID uint, account string, cfg AutoReserveConfig, t arOpenTarget, waiting bool) string {
	activityID := t.ActivityID
	r.mu.Lock()
	r.inflight++
	if r.inflight > r.maxInflight {
		r.maxInflight = r.inflight
	}
	r.mu.Unlock()
	if r.delay > 0 {
		time.Sleep(r.delay)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inflight--
	c := arOpenCall{jobID, activityID, cfg.DryRun, time.Now(), waiting}
	r.calls = append(r.calls, c)
	if len(r.results) > 0 {
		res := r.results[0]
		r.results = r.results[1:]
		return res
	}
	if r.decide != nil {
		return r.decide(c, len(r.calls))
	}
	return arTrySubmitted
}

func (r *arOpenRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

func (r *arOpenRecorder) snapshot() []arOpenCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]arOpenCall{}, r.calls...)
}

func arOpenTestSetup(t *testing.T, jobID uint, enabled, dryRun bool) *arOpenRecorder {
	arOpenTestDB(t)
	rec := &arOpenRecorder{}
	oldTry, oldLead, oldTick, oldWin, oldPrep, oldEarly := arOpenSubmitFunc, arOpenLeadIn, arOpenTickIn, arOpenWindow, arOpenPrepareFunc, arOpenEarlyLead
	oldLoad := arOpenLoadFunc
	arOpenSubmitFunc = rec.fn
	arOpenPrepareFunc = func(uint, arOpenTarget) {
		rec.mu.Lock()
		rec.prepared++
		rec.mu.Unlock()
	}
	arOpenLeadIn = 20 * time.Millisecond
	arOpenEarlyLead = 50 * time.Millisecond
	arOpenTickIn = 20 * time.Millisecond
	arOpenWindow = 3 * time.Second
	arOpenLoadFunc = func(id uint) (*AutoReserveJobView, error) {
		return &AutoReserveJobView{ID: id, Enabled: enabled, DryRun: dryRun, IntervalSeconds: 15, AccountName: "test"}, nil
	}
	arOpens.mu.Lock()
	arOpens.jobs = map[uint]map[string]*arOpenTarget{}
	arOpens.active = map[uint]bool{}
	arOpens.scope = map[uint]string{}
	arOpens.done = map[uint]chan struct{}{}
	arOpens.mu.Unlock()
	t.Cleanup(func() {
		arOpens.stop(jobID)
		time.Sleep(60 * time.Millisecond)
		arOpenSubmitFunc, arOpenLeadIn, arOpenTickIn, arOpenWindow, arOpenPrepareFunc, arOpenEarlyLead = oldTry, oldLead, oldTick, oldWin, oldPrep, oldEarly
		arOpenLoadFunc = oldLoad
	})
	return rec
}

func arWaitFor(cond func() bool, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		time.Sleep(2 * time.Millisecond)
	}
	return cond()
}

// 早上的场景：15 秒间隔，距报名开始约 84 秒（大于间隔），也必须安排到点快速扫描。
// 快速扫描在报名开始前 lead 启动；本地显示未到报名时间时，只在提前窗口内才允许提交。
func TestOpenScheduledRegardlessOfInterval(t *testing.T) {
	rec := arOpenTestSetup(t, 2, true, false)
	arOpens.start(2)
	now := time.Now()
	start := now.Add(600 * time.Millisecond)
	n := arOpens.schedule(2, []arOpenHint{{ActivityID: "42357", Name: "纸巾彩虹爬升", StartMs: start.UnixMilli()}}, now)
	if n != 1 {
		t.Fatalf("应安排 1 个到点预约，实际 %d", n)
	}
	d, _ := arNextPollDelay(15 * time.Second)
	if d != 15*time.Second {
		t.Fatalf("普通轮询应保持间隔，实际 %v", d)
	}
	if !arWaitFor(func() bool { return rec.count() >= 1 }, 2*time.Second) {
		t.Fatal("应直接提交")
	}
	first := rec.snapshot()[0]
	want := start.Add(-20 * time.Millisecond)
	if first.at.Before(want.Add(-8 * time.Millisecond)) {
		t.Fatalf("不应早于报名开始前 20ms 提交：早了 %v", want.Sub(first.at))
	}
	if first.at.After(start.Add(40 * time.Millisecond)) {
		t.Fatalf("应在报名开始前 20ms 左右提交，实际相对开始 %v", first.at.Sub(start))
	}
	if first.waiting {
		t.Fatal("第一次应按正式报名 waitingFlag=false 提交")
	}
	if !arWaitFor(func() bool { return rec.prepared >= 1 }, time.Second) {
		t.Fatal("开放前应提前准备并记录报名请求")
	}
	time.Sleep(150 * time.Millisecond)
	if rec.count() != 1 {
		t.Fatalf("提交成功后不应继续，实际 %d", rec.count())
	}
	if n := arOpens.schedule(2, []arOpenHint{{ActivityID: "42357", StartMs: start.UnixMilli()}}, time.Now()); n != 0 {
		t.Fatalf("已安排过的活动不应重复安排，实际 %d", n)
	}
}

// 未到报名时间时按约 20ms 重试，且不叠加并发。
func TestOpenFastRetryEvery20msNoOverlap(t *testing.T) {
	rec := arOpenTestSetup(t, 2, true, false)
	rec.delay = 15 * time.Millisecond
	rec.decide = func(c arOpenCall, n int) string {
		if n < 6 {
			return arTryNotYet
		}
		return arTrySubmitted
	}
	arOpens.start(2)
	now := time.Now()
	arOpens.schedule(2, []arOpenHint{{ActivityID: "A", StartMs: now.Add(50 * time.Millisecond).UnixMilli()}}, now)
	if !arWaitFor(func() bool { return rec.count() >= 6 }, 3*time.Second) {
		t.Fatalf("应重试直到提交，实际 %d", rec.count())
	}
	calls := rec.snapshot()
	for i := 1; i < 6; i++ {
		gap := calls[i].at.Sub(calls[i-1].at)
		// 上一次耗时 15ms + 20ms 间隔，放宽到 120ms
		if gap > 120*time.Millisecond {
			t.Fatalf("第 %d 次重试间隔过长：%v", i, gap)
		}
	}
	if rec.maxInflight != 1 {
		t.Fatalf("同一活动不应并发提交，最大并发 %d", rec.maxInflight)
	}
	time.Sleep(150 * time.Millisecond)
	if rec.count() != 6 {
		t.Fatalf("成功后不应继续，实际 %d", rec.count())
	}
}

// 报名开始前失败保持正式报名；开始后正式报名失败（无法判断已满）下一次改候补，再失败回到正式。
func TestOpenWaitingFallbackAlternates(t *testing.T) {
	rec := arOpenTestSetup(t, 2, true, false)
	arOpenWindow = 2 * time.Second
	rec.decide = func(c arOpenCall, n int) string {
		if n >= 40 {
			return arTrySubmitted
		}
		if c.at.Before(time.UnixMilli(0)) {
			return arTryNotYet
		}
		return arTryFailed
	}
	arOpens.start(2)
	now := time.Now()
	start := now.Add(300 * time.Millisecond)
	rec.decide = func(c arOpenCall, n int) string {
		if n >= 30 {
			return arTrySubmitted
		}
		if c.at.Before(start) {
			return arTryNotYet
		}
		return arTryFailed
	}
	arOpens.schedule(2, []arOpenHint{{ActivityID: "A", StartMs: start.UnixMilli()}}, now)
	if !arWaitFor(func() bool { return rec.count() >= 30 }, 4*time.Second) {
		t.Fatalf("应持续重试，实际 %d", rec.count())
	}
	calls := rec.snapshot()
	sawWait := false
	prevWait := false
	for i, c := range calls[:30] {
		if c.at.Before(start) && c.waiting {
			t.Fatalf("开始前第 %d 次不应按候补提交", i)
		}
		if c.waiting {
			sawWait = true
			if prevWait {
				t.Fatalf("候补失败后应回到正式报名，第 %d 次仍是候补", i)
			}
		}
		prevWait = c.waiting
	}
	if !sawWait {
		t.Fatal("开始后正式报名失败，应尝试过候补")
	}
}

// 服务器表示已满：之后改按候补提交；成功后不再提交。
func TestOpenFullSwitchesToWaiting(t *testing.T) {
	rec := arOpenTestSetup(t, 2, true, false)
	rec.results = []string{arTryFull, arTryFailed, arTrySubmitted}
	arOpens.start(2)
	now := time.Now()
	arOpens.schedule(2, []arOpenHint{{ActivityID: "A", StartMs: now.UnixMilli()}}, now)
	if !arWaitFor(func() bool { return rec.count() >= 3 }, 2*time.Second) {
		t.Fatalf("应重试到成功，实际 %d", rec.count())
	}
	calls := rec.snapshot()
	if calls[0].waiting || !calls[1].waiting || !calls[2].waiting {
		t.Fatalf("已满后应改为候补：%v %v %v", calls[0].waiting, calls[1].waiting, calls[2].waiting)
	}
	time.Sleep(150 * time.Millisecond)
	if rec.count() != 3 {
		t.Fatalf("成功后不应再提交候补，实际 %d", rec.count())
	}
}

// 提交失败（仍值得重试）也按 20ms 再试；提前被拒同样继续。
func TestOpenRetryAfterFailure(t *testing.T) {
	rec := arOpenTestSetup(t, 2, true, false)
	rec.results = []string{arTryEarlyRejected, arTryFailed, arTryFailed, arTrySubmitted}
	arOpens.start(2)
	now := time.Now()
	arOpens.schedule(2, []arOpenHint{{ActivityID: "A", StartMs: now.UnixMilli()}}, now)
	if !arWaitFor(func() bool { return rec.count() == 4 }, 2*time.Second) {
		t.Fatalf("失败后应继续快速重试，实际 %d", rec.count())
	}
}

// 快速扫描有时间窗口，过了交回普通轮询。
func TestOpenFastWindowEnds(t *testing.T) {
	rec := arOpenTestSetup(t, 2, true, false)
	arOpenWindow = 300 * time.Millisecond
	rec.decide = func(c arOpenCall, n int) string { return arTryNotYet }
	arOpens.start(2)
	now := time.Now()
	arOpens.schedule(2, []arOpenHint{{ActivityID: "A", StartMs: now.UnixMilli()}}, now)
	time.Sleep(900 * time.Millisecond)
	c := rec.count()
	if c < 3 {
		t.Fatalf("窗口内应多次重试，实际 %d", c)
	}
	time.Sleep(200 * time.Millisecond)
	if rec.count() != c {
		t.Fatalf("窗口结束后不应继续，之前 %d 现在 %d", c, rec.count())
	}
}

// 长搜索进行中：搜索轮次占着别的活动时，到点扫描不被堵住；同一活动被搜索轮次处理时不重复提交。
func TestOpenNotBlockedByLongSearch(t *testing.T) {
	rec := arOpenTestSetup(t, 2, true, false)
	arOpens.start(2)
	releaseOther, ok := arClaimActivity(2, "other")
	if !ok {
		t.Fatal("claim other")
	}
	defer releaseOther()
	searchDone := make(chan struct{})
	go func() { time.Sleep(1500 * time.Millisecond); close(searchDone) }()

	now := time.Now()
	arOpens.schedule(2, []arOpenHint{{ActivityID: "A", StartMs: now.Add(200 * time.Millisecond).UnixMilli()}}, now)
	if !arWaitFor(func() bool { return rec.count() >= 1 }, time.Second) {
		t.Fatal("到点快速扫描应执行")
	}
	select {
	case <-searchDone:
		t.Fatal("到点扫描等到了长搜索结束")
	default:
	}

	releaseB, ok := arClaimActivity(2, "B")
	if !ok {
		t.Fatal("claim B")
	}
	now = time.Now()
	arOpens.schedule(2, []arOpenHint{{ActivityID: "B", StartMs: now.Add(100 * time.Millisecond).UnixMilli()}}, now)
	time.Sleep(400 * time.Millisecond)
	for _, c := range rec.snapshot() {
		if c.activityID == "B" {
			t.Fatal("搜索轮次正在处理的活动不应被到点扫描重复提交")
		}
	}
	releaseB()
	if !arWaitFor(func() bool {
		for _, c := range rec.snapshot() {
			if c.activityID == "B" {
				return true
			}
		}
		return false
	}, time.Second) {
		t.Fatal("搜索轮次释放后，快速扫描应继续尝试 B")
	}
	<-searchDone
}

// 停止监控后，待触发的扫描取消；进行中的扫描也会停止。
func TestOpenStopCancelsRunningScan(t *testing.T) {
	rec := arOpenTestSetup(t, 2, true, false)
	rec.decide = func(c arOpenCall, n int) string { return arTryNotYet }
	arOpens.start(2)
	now := time.Now()
	arOpens.schedule(2, []arOpenHint{{ActivityID: "S", StartMs: now.Add(300 * time.Millisecond).UnixMilli()}}, now)
	arOpens.stop(2)
	time.Sleep(500 * time.Millisecond)
	if rec.count() != 0 {
		t.Fatalf("停止后不应触发，实际 %d", rec.count())
	}
	if n := arOpens.schedule(2, []arOpenHint{{ActivityID: "S2", StartMs: now.Add(100 * time.Millisecond).UnixMilli()}}, now); n != 0 {
		t.Fatal("监控未运行时不应安排")
	}

	arOpens.start(2)
	now = time.Now()
	arOpens.schedule(2, []arOpenHint{{ActivityID: "R", StartMs: now.UnixMilli()}}, now)
	if !arWaitFor(func() bool { return rec.count() >= 2 }, time.Second) {
		t.Fatal("扫描应开始")
	}
	arOpens.stop(2)
	time.Sleep(80 * time.Millisecond)
	c := rec.count()
	time.Sleep(200 * time.Millisecond)
	if rec.count() != c {
		t.Fatalf("停止后进行中的扫描应结束，之前 %d 现在 %d", c, rec.count())
	}
}

// 已处理、已有熔断的活动：已处理不提交；熔断中的活动在快速扫描里仍尝试（不被熔断挡住）。
func TestOpenDoneSkippedBreakerIgnored(t *testing.T) {
	rec := arOpenTestSetup(t, 2, true, false)
	arOpens.start(2)
	jobMarkDone(2, "D", "registered")
	for i := 0; i < 3; i++ {
		arBreakerRecordFailure(2, "K", "熔断活动", "", "", "报名失败 HTTP 400 code=400", false)
	}
	if !arBreakerSkip(2, "K", time.Now()) {
		t.Fatal("前置条件：K 应处于熔断")
	}
	now := time.Now()
	arOpens.schedule(2, []arOpenHint{
		{ActivityID: "D", StartMs: now.Add(100 * time.Millisecond).UnixMilli()},
		{ActivityID: "K", StartMs: now.Add(100 * time.Millisecond).UnixMilli()},
	}, now)
	if !arWaitFor(func() bool { return rec.count() >= 1 }, time.Second) {
		t.Fatal("熔断中的活动在到点快速扫描中也应尝试")
	}
	for _, c := range rec.snapshot() {
		if c.activityID == "D" {
			t.Fatal("已处理活动不应提交")
		}
	}
}

func TestOpenDryRunKeepsDryRun(t *testing.T) {
	rec := arOpenTestSetup(t, 3, true, true)
	arOpens.start(3)
	now := time.Now()
	arOpens.schedule(3, []arOpenHint{{ActivityID: "A", StartMs: now.Add(100 * time.Millisecond).UnixMilli()}}, now)
	if !arWaitFor(func() bool { return rec.count() >= 1 }, time.Second) {
		t.Fatal("演练模式也应到点尝试（由预约函数内部保证不真实提交）")
	}
	if !rec.snapshot()[0].dryRun {
		t.Fatal("演练模式的到点预约必须带 dryRun")
	}
	jobMarkDrySeen(3, "B")
	now = time.Now()
	arOpens.schedule(3, []arOpenHint{{ActivityID: "B", StartMs: now.Add(100 * time.Millisecond).UnixMilli()}}, now)
	time.Sleep(300 * time.Millisecond)
	for _, c := range rec.snapshot() {
		if c.activityID == "B" {
			t.Fatal("演练已看过的活动不应再次处理")
		}
	}
}

func TestOpenDisabledJob(t *testing.T) {
	rec := arOpenTestSetup(t, 2, false, false)
	arOpens.start(2)
	now := time.Now()
	arOpens.schedule(2, []arOpenHint{{ActivityID: "A", StartMs: now.Add(100 * time.Millisecond).UnixMilli()}}, now)
	time.Sleep(400 * time.Millisecond)
	if rec.count() != 0 {
		t.Fatal("任务已关闭时不应提交")
	}
}

// 监控范围变化后，旧范围里尚未触发的活动不再提交。
func TestOpenScopeChangeCancels(t *testing.T) {
	rec := arOpenTestSetup(t, 2, true, false)
	arOpens.start(2)
	now := time.Now()
	arOpens.schedule(2, []arOpenHint{{ActivityID: "A", StartMs: now.Add(400 * time.Millisecond).UnixMilli()}}, now)
	v := &AutoReserveJobView{ID: 2, Enabled: true, AccountName: "other-account"}
	arOpens.reconcile(2, v, nil, nil, time.Now())
	time.Sleep(600 * time.Millisecond)
	if rec.count() != 0 {
		t.Fatalf("更换账号后旧的待触发活动不应提交，实际 %d", rec.count())
	}
}

func TestRegisterNotStartedDesc(t *testing.T) {
	if !arRegisterNotStartedDesc("报名未开始") || arRegisterNotStartedDesc("名额不足") {
		t.Fatal("未开始判断错误")
	}
}
