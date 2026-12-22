package main

import (
	"fmt"
	"time"
)

// 自动预约 · 对准报名开始时间唤醒
//
// 固定间隔轮询时，活动可能在两轮之间开放，最多晚一个间隔才尝试，热门活动可能已经约满。
// 每轮搜索结果里已经有各活动的 registrationStartTime，所以：
//   - 若监控园所里有活动将在下一次间隔之前开始报名，就把下一次唤醒提前到
//     「报名开始时间 + arOpenSkewBuffer」，开放后尽快尝试；
//   - 若某活动刚开始报名不久（arOpenRecheckWindow 内）但搜索结果仍显示不在报名时间内，
//     可能是本机与服务器时钟有偏差，按 arOpenRecheckDelay 再查一次，最多 arOpenMaxTries 次；
//   - 其它情况保持原来的轮询间隔。
// 任何情况下两次尝试之间至少间隔 arMinWakeDelay，避免频繁请求接口。

const (
	arOpenSkewBuffer    = 1 * time.Second
	arMinWakeDelay      = 3 * time.Second
	arOpenRecheckDelay  = 5 * time.Second
	arOpenRecheckWindow = 2 * time.Minute
	arOpenMaxTries      = 3
)

// arOpenHint 一个监控范围内、尚未开始报名或刚开始报名的活动。
type arOpenHint struct {
	ActivityID string
	Name       string
	StartMs    int64
	OrgID      string
	OrgName    string
	// JustOpenedNotInRange: 报名开始时间已过不久，但搜索结果 timeInRegistrationRange=0
	JustOpenedNotInRange bool
}

func arCollectOpenHints(jobID uint, cfg AutoReserveConfig, rows []map[string]any, nowMs int64) []arOpenHint {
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
		if rs <= 0 {
			continue
		}
		if n, ok := arAnyInt(dto["userJoin"]); ok && n != 0 {
			continue
		}
		if jobIsDone(jobID, id) {
			continue
		}
		name := arAnyStr(dto["activityName"])
		if name == "" {
			name = arAnyStr(row["mapName"])
		}
		if rs > nowMs {
			seen[id] = true
			out = append(out, arOpenHint{ActivityID: id, Name: name, OrgID: orgID, OrgName: arAnyStr(row["orgName"]), StartMs: rs})
			continue
		}
		if nowMs-rs <= arOpenRecheckWindow.Milliseconds() {
			if n, ok := arAnyInt(dto["timeInRegistrationRange"]); ok && n == 0 {
				seen[id] = true
				out = append(out, arOpenHint{ActivityID: id, Name: name, StartMs: rs, JustOpenedNotInRange: true})
			}
		}
	}
	return out
}

// arNextPollDelay 普通轮询的等待时间。到点预约由独立定时器负责（见 auto_reserve_open.go），
// 不再根据「距报名开始是否小于轮询间隔」提前唤醒并重跑整轮搜索。
func arNextPollDelay(interval time.Duration) (time.Duration, string) {
	return interval, fmt.Sprintf("按轮询间隔 %d 秒", int(interval.Seconds()))
}
