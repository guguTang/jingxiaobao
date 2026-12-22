package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// 自动预约 · 活动列表
// 每一轮监控扫描拿到搜索结果后，按监控园所过滤，生成「活动列表」并保存到 auto-reserve/activities.json。
//
// 显示规则（只用搜索结果 poiActivityDTO 里的真实字段）：
//   registrationStartTime  报名开始时间（毫秒时间戳）
//   registrationEndTime    报名结束时间（毫秒时间戳）
//   activityStatus         0 未开始，1 进行中，2 已结束
// 配置 upcomingWindowHours（单位：小时）：
//   - 「可预约」：活动未开始（activityStatus=0），且现在处于报名时间内
//     （registrationStartTime <= now <= registrationEndTime）。
//   - 「即将开放」：活动未开始，报名开始时间在未来，且 registrationStartTime - now <= upcomingWindowHours 小时。
//   - upcomingWindowHours = 0 时只显示当前可预约的活动。
// 这个时长只影响列表显示，不影响自动预约本身：自动预约仍只在详情判断为可报名或候补时提交。

const autoReserveActivitiesFile = "activities.json"

type AutoReserveActivityItem struct {
	ActivityID            string `json:"activityId"`
	ActivityName          string `json:"activityName"`
	OrgID                 string `json:"orgId"`
	OrgName               string `json:"orgName"`
	ActivityStatus        string `json:"activityStatus"`
	ActivityStatusName    string `json:"activityStatusName"`
	IsWait                int64  `json:"isWait"`
	IsWaitName            string `json:"isWaitName"`
	UserJoin              int64  `json:"userJoin"`
	UserJoinName          string `json:"userJoinName"`
	RegistrationStartTime int64  `json:"registrationStartTime"`
	RegistrationEndTime   int64  `json:"registrationEndTime"`
	StartTime             int64  `json:"startTime"`
	// DisplayState: open 当前可预约 / upcoming 即将开放
	DisplayState string `json:"displayState"`
	// OpensInMinutes: 即将开放时，距报名开始还有多少分钟
	OpensInMinutes int64 `json:"opensInMinutes,omitempty"`
	// Processed: 已正式处理（done），自动预约不会再处理
	Processed bool `json:"processed"`
	// Breaker: 熔断暂停/停止时的提示文字，读取活动列表时实时计算
	Breaker string `json:"breaker,omitempty"`
}

type autoReserveActivitySnapshot struct {
	ScannedAt           string                    `json:"scannedAt"`
	UpcomingWindowHours int                       `json:"upcomingWindowHours"`
	RowCount            int                       `json:"rowCount"`
	Items               []AutoReserveActivityItem `json:"items"`
	// OrgActivities：监控园所（未选园所时为搜索到的全部园所）的相关活动，按园所分组，供「监控范围」展示。
	// 不受显示时长限制；每个园所最多保留 arOrgActivitiesPerOrg 条，优先可预约、即将开放。
	OrgActivities map[string][]AutoReserveScanActivity `json:"orgActivities,omitempty"`
}

var arActivities = struct {
	mu   sync.Mutex
	snap autoReserveActivitySnapshot
}{snap: autoReserveActivitySnapshot{Items: []AutoReserveActivityItem{}}}

func arActivitiesPath() string {
	return filepath.Join(autoReserveDir(), autoReserveActivitiesFile)
}

func arLoadActivities() {
	b, err := os.ReadFile(arActivitiesPath())
	if err != nil {
		return
	}
	var s autoReserveActivitySnapshot
	if json.Unmarshal(b, &s) == nil {
		if s.Items == nil {
			s.Items = []AutoReserveActivityItem{}
		}
		arActivities.mu.Lock()
		arActivities.snap = s
		arActivities.mu.Unlock()
	}
}

func arUpcomingHours(cfg AutoReserveConfig) int {
	if cfg.UpcomingWindowHours == nil {
		return 24
	}
	h := *cfg.UpcomingWindowHours
	if h < 0 {
		h = 0
	}
	return h
}

// arActivityDisplayState 返回 open / upcoming / ""（不显示）。
func arActivityDisplayState(dto map[string]any, nowMs int64, windowHours int) (string, int64) {
	status, ok := arAnyInt(dto["activityStatus"])
	if !ok || status != 0 {
		return "", 0
	}
	rs, rsOK := arAnyInt(dto["registrationStartTime"])
	re, reOK := arAnyInt(dto["registrationEndTime"])
	if !rsOK || rs <= 0 {
		return "", 0
	}
	if nowMs >= rs {
		if reOK && re > 0 && nowMs <= re {
			return "open", 0
		}
		return "", 0
	}
	if windowHours <= 0 {
		return "", 0
	}
	diff := rs - nowMs
	if diff <= int64(windowHours)*3600*1000 {
		mins := (diff + 59999) / 60000
		return "upcoming", mins
	}
	return "", 0
}

func arInt64(v any) int64 {
	n, _ := arAnyInt(v)
	return n
}

// arRefreshActivityList 用本轮搜索结果刷新活动列表。
func arRefreshActivityList(cfg AutoReserveConfig, rows []map[string]any) {
	now := time.Now()
	nowMs := now.UnixMilli()
	hours := arUpcomingHours(cfg)
	orgSet := map[string]bool{}
	for _, o := range cfg.Orgs {
		if o.OrgID != "" {
			orgSet[o.OrgID] = true
		}
	}
	items := []AutoReserveActivityItem{}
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
		state, mins := arActivityDisplayState(dto, nowMs, hours)
		if state == "" {
			continue
		}
		seen[id] = true
		name := arAnyStr(dto["activityName"])
		if name == "" {
			name = arAnyStr(row["mapName"])
		}
		items = append(items, AutoReserveActivityItem{
			ActivityID:            id,
			ActivityName:          name,
			OrgID:                 orgID,
			OrgName:               arAnyStr(row["orgName"]),
			ActivityStatus:        arAnyStr(dto["activityStatus"]),
			ActivityStatusName:    arAnyStr(dto["activityStatusName"]),
			IsWait:                arInt64(dto["isWait"]),
			IsWaitName:            arAnyStr(dto["isWaitName"]),
			UserJoin:              arInt64(dto["userJoin"]),
			UserJoinName:          arAnyStr(dto["userJoinName"]),
			RegistrationStartTime: arInt64(dto["registrationStartTime"]),
			RegistrationEndTime:   arInt64(dto["registrationEndTime"]),
			StartTime:             arInt64(dto["startTime"]),
			DisplayState:          state,
			OpensInMinutes:        mins,
			Processed:             arStore.isDone(id),
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].DisplayState != items[j].DisplayState {
			return items[i].DisplayState == "open"
		}
		return items[i].RegistrationStartTime < items[j].RegistrationStartTime
	})
	snap := autoReserveActivitySnapshot{
		ScannedAt:           now.Format("2006-01-02 15:04:05"),
		UpcomingWindowHours: hours,
		RowCount:            len(rows),
		Items:               items,
	}
	arActivities.mu.Lock()
	arActivities.snap = snap
	arActivities.mu.Unlock()
	if autoReserveEnsureDir() == nil {
		if b, err := json.MarshalIndent(snap, "", "  "); err == nil {
			_ = os.WriteFile(arActivitiesPath(), b, 0o600)
		}
	}
}

func arActivitySnapshot() autoReserveActivitySnapshot {
	arActivities.mu.Lock()
	defer arActivities.mu.Unlock()
	s := arActivities.snap
	if s.Items == nil {
		s.Items = []AutoReserveActivityItem{}
	}
	return s
}

// GET /api/auto-reserve/activities
func handleAutoReserveActivities(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	writeJSON(w, 200, map[string]any{
		"snapshot":            arActivitySnapshot(),
		"upcomingWindowHours": arUpcomingHours(arStore.getConfig()),
	})
}

// POST /api/auto-reserve/activities/refresh 只搜索并刷新活动列表，不做任何报名。
func handleAutoReserveActivitiesRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	cfg := arStore.getConfig()
	rows, err := arSearchAllRows(cfg)
	if err != nil {
		writeJSON(w, 502, map[string]any{"error": "搜索失败：" + err.Error()})
		return
	}
	arRefreshActivityList(cfg, rows)
	handleAutoReserveActivities(w, &http.Request{Method: http.MethodGet, URL: r.URL})
}
