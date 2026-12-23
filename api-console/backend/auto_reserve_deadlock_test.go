package main

import (
	"fmt"
	"testing"
	"time"
)

func arDeadlockTestCfg() AutoReserveConfig {
	return AutoReserveConfig{
		DryRun:             true,
		ContactName:        "测试家长",
		ParentIdentityList: []string{"妈妈"},
		ContactPhone:       "00000000000",
		Address:            "测试地址",
	}
}

func arClearPreparedPayloads() {
	arPreparedPayloadMu.Lock()
	arPreparedPayloads = map[string]arPreparedPayload{}
	arPreparedPayloadMu.Unlock()
}

func arWaitDone(t *testing.T, done <-chan struct{}, d time.Duration, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s 超时未返回，监控或到点提交被卡住", what)
	}
}

// 普通轮询尝试预约必须能返回。旧实现会在 arWithProxyAccount 里再次锁 arProxyAccountMu，永久卡住。
func TestTryReserveJobDoesNotDeadlock(t *testing.T) {
	arOpenTestDB(t)
	arClearPreparedPayloads()
	done := make(chan struct{})
	go func() {
		_ = arTryReserveJobOutcome(2, "gyr", arDeadlockTestCfg(), "42408", "海底总动员", "org", "园所")
		close(done)
	}()
	arWaitDone(t, done, 2*time.Second, "普通轮询尝试预约")
}

// 开放前记录报名请求同样会拉详情，不能再被全局账号锁卡死。
func TestBuildPreparedPayloadDoesNotDeadlock(t *testing.T) {
	arOpenTestDB(t)
	arClearPreparedPayloads()
	done := make(chan struct{})
	go func() {
		_, _ = arBuildPreparedPayload(2, "gyr", arDeadlockTestCfg(), arOpenTarget{ActivityID: "44740", Name: "北园活动"})
		close(done)
	}()
	arWaitDone(t, done, 2*time.Second, "开放前记录报名请求")
}

func TestOpenPrepareDoesNotDeadlock(t *testing.T) {
	arOpenTestDB(t)
	arClearPreparedPayloads()
	oldLoad := arOpenLoadFunc
	arOpenLoadFunc = func(id uint) (*AutoReserveJobView, error) {
		return &AutoReserveJobView{ID: id, Enabled: true, DryRun: false, AccountName: "gyr", ContactName: "测试家长"}, nil
	}
	t.Cleanup(func() { arOpenLoadFunc = oldLoad })
	done := make(chan struct{})
	go func() {
		arOpenPrepare(2, arOpenTarget{ActivityID: "44740", Name: "北园活动"})
		close(done)
	}()
	arWaitDone(t, done, 2*time.Second, "开放前准备")
}

// 普通轮询正在拉详情时，到点直接提交必须能继续，不能等轮询的网络请求结束。
func TestDirectSubmitNotBlockedBySlowPoll(t *testing.T) {
	arOpenTestDB(t)
	arClearPreparedPayloads()
	oldFetch := arFetchDetailAsFn
	started := make(chan struct{})
	arFetchDetailAsFn = func(activityID, account string) (map[string]any, error) {
		if activityID == "42408" {
			close(started)
			time.Sleep(800 * time.Millisecond)
		}
		return nil, fmt.Errorf("测试：不访问真实详情接口")
	}
	t.Cleanup(func() { arFetchDetailAsFn = oldFetch })

	pollDone := make(chan struct{})
	go func() {
		_ = arTryReserveJobOutcome(2, "gyr", arDeadlockTestCfg(), "42408", "海底总动员", "org", "园所")
		close(pollDone)
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("普通轮询没有开始拉详情")
	}

	arPreparedPayloadPut(2, "44740", map[string]any{"activityId": "44740", "babyIdList": []any{}})
	submitDone := make(chan string)
	go func() {
		submitDone <- arOpenSubmitPrepared(2, "gyr", arDeadlockTestCfg(), arOpenTarget{ActivityID: "44740", Name: "北园活动"}, false)
	}()
	select {
	case out := <-submitDone:
		if out != arTrySubmitted {
			t.Fatalf("到点直接提交应完成，实际 %s", out)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("普通轮询尚未结束时，到点直接提交被堵住")
	}
	arWaitDone(t, pollDone, 2*time.Second, "慢详情的普通轮询")
}

// 到点扫描进行中时，另一活动的普通轮询也不能被全局账号锁堵住。
func TestPollNotBlockedBySlowDirectSubmit(t *testing.T) {
	arOpenTestDB(t)
	arClearPreparedPayloads()
	oldFetch := arFetchDetailAsFn
	started := make(chan struct{})
	arFetchDetailAsFn = func(activityID, account string) (map[string]any, error) {
		if activityID == "44740" {
			close(started)
			time.Sleep(800 * time.Millisecond)
		}
		return nil, fmt.Errorf("测试：不访问真实详情接口")
	}
	t.Cleanup(func() { arFetchDetailAsFn = oldFetch })

	submitDone := make(chan struct{})
	go func() {
		_, _ = arBuildPreparedPayload(2, "gyr", arDeadlockTestCfg(), arOpenTarget{ActivityID: "44740", Name: "北园活动"})
		close(submitDone)
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("到点准备没有开始拉详情")
	}

	pollDone := make(chan struct{})
	go func() {
		_ = arTryReserveJobOutcome(2, "gyr", arDeadlockTestCfg(), "42408", "海底总动员", "org", "园所")
		close(pollDone)
	}()
	arWaitDone(t, pollDone, 300*time.Millisecond, "到点准备尚未结束时的普通轮询")
	arWaitDone(t, submitDone, 2*time.Second, "慢详情的到点准备")
}
