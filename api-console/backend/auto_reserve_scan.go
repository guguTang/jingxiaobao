package main

import (
	"encoding/json"
	"sort"
	"fmt"
	"strings"
	"time"
)

// 自动预约 · 扫描园所
// 之前的问题：带关键字时另外拼了一个请求体，没有已保存搜索模板里的 longitude / latitude，
// 接口返回业务码 500「经度不能为空」，错误被忽略；同时又把不带关键字的第一页（50 条）园所合并进来，
// 所以列表里只有第一页的几个园所，关键字不起作用。
//
// 现在：关键字直接放进与监控搜索相同的请求体（从已保存模板出发，保留经纬度等字段），发给接口的 keywords；
// 并按 pageIndex 翻页取完所有结果（最多 arScanMaxPages 页），再按 orgId 去重列出园所。
// 接口的 keywords 会同时匹配园所名和活动名（例如「手工」会返回活动名含「手工」的其它园所），
// 所以每个园所标出是「园所名匹配」还是「仅活动名匹配」，列表按园所名匹配优先。

// 每页 500 条（接口接受 500），最多 60 页，即最多 30000 条；超过时返回 truncated=true。
const arScanPageSize = 500
const arScanMaxPages = 60

type arSearchPage struct {
	Rows  []map[string]any
	Total int
}

func arSearchPageRows(cfg AutoReserveConfig, keywords string, page int) (arSearchPage, error) {
	return arSearchPageRowsAs(cfg, keywords, page, "")
}

func arSearchPageRowsAs(cfg AutoReserveConfig, keywords string, page int, accountName string) (arSearchPage, error) {
	_, rec, err := findTemplateByPath("poi/getSimplePage")
	if err != nil {
		return arSearchPage{}, err
	}
	bodyMap := map[string]any{}
	if rec.Body != nil && *rec.Body != "" {
		_ = json.Unmarshal([]byte(*rec.Body), &bodyMap)
	}
	bodyMap["keywords"] = keywords
	bodyMap["activityStatus"] = []any{}
	bodyMap["activityRegisterStatus"] = []any{}
	bodyMap["activityAge"] = []any{}
	bodyMap["activityType"] = []any{}
	bodyMap["activityTheme"] = []any{}
	bodyMap["activityCycles"] = []any{}
	delete(bodyMap, "startTime")
	delete(bodyMap, "endTime")
	bodyMap["availableOnly"] = false
	bodyMap["pageIndex"] = page
	bodyMap["pageSize"] = arScanPageSize
	bodyMap["dataType"] = 6
	if len(cfg.RegionPath) >= 1 {
		bodyMap["pcode"] = cfg.RegionPath[0]
	} else {
		delete(bodyMap, "pcode")
	}
	if len(cfg.RegionPath) >= 2 {
		bodyMap["citycode"] = cfg.RegionPath[1]
	} else {
		delete(bodyMap, "citycode")
	}
	if len(cfg.RegionPath) >= 3 {
		bodyMap["adcode"] = cfg.RegionPath[2]
	} else {
		delete(bodyMap, "adcode")
	}
	b, _ := json.Marshal(bodyMap)
	body := string(b)
	status, text, sendErr := proxySavedAs(rec, "POST", rec.URL, &body, 20*time.Second, accountName)
	if sendErr != nil {
		return arSearchPage{}, sendErr
	}
	if status < 200 || status >= 300 {
		return arSearchPage{}, fmt.Errorf("搜索 HTTP %d", status)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return arSearchPage{}, fmt.Errorf("搜索响应不是 JSON")
	}
	if st := arMap(parsed["status"]); st != nil {
		code := arAnyStr(st["code"])
		if code != "" && code != "200" {
			return arSearchPage{}, fmt.Errorf("搜索接口返回 %s：%s", code, arAnyStr(st["desc"]))
		}
	}
	data := arMap(parsed["data"])
	out := arSearchPage{Rows: []map[string]any{}}
	if data != nil {
		for _, item := range arList(data["rows"]) {
			if m := arMap(item); m != nil {
				out.Rows = append(out.Rows, m)
			}
		}
		out.Total = int(arInt64(data["total"]))
	}
	return out, nil
}

type arScanResult struct {
	Rows      []map[string]any
	Total     int
	Pages     int
	Truncated bool
}

// arSearchAllPages 翻页取完搜索结果。
func arSearchAllPages(cfg AutoReserveConfig, keywords string) (arScanResult, error) {
	return arSearchAllPagesAs(cfg, keywords, "")
}

func arSearchAllPagesAs(cfg AutoReserveConfig, keywords string, accountName string) (arScanResult, error) {
	res := arScanResult{Rows: []map[string]any{}}
	for page := 1; page <= arScanMaxPages; page++ {
		p, err := arSearchPageRows(cfg, keywords, page)
		if err != nil {
			return res, err
		}
		res.Pages = page
		res.Total = p.Total
		res.Rows = append(res.Rows, p.Rows...)
		if len(p.Rows) == 0 || len(res.Rows) >= p.Total {
			return res, nil
		}
	}
	res.Truncated = len(res.Rows) < res.Total
	return res, nil
}

type AutoReserveScanOrg struct {
	OrgID   string `json:"orgId"`
	OrgName string `json:"orgName"`
	// NameMatch：园所名包含关键字（没有关键字时为 true）
	NameMatch bool `json:"nameMatch"`
	// ActivityCount：本次搜索结果里该园所的活动条数
	ActivityCount int `json:"activityCount"`
	// Activities：本次搜索结果里该园所的相关活动（只含活动字段，不含地址等）
	Activities []AutoReserveScanActivity `json:"activities"`
}

// AutoReserveScanActivity 扫描园所时附带的活动摘要。
type AutoReserveScanActivity struct {
	ActivityID            string `json:"activityId"`
	ActivityName          string `json:"activityName"`
	ActivityStatus        string `json:"activityStatus"`
	ActivityStatusName    string `json:"activityStatusName"`
	IsWait                int64  `json:"isWait"`
	UserJoin              int64  `json:"userJoin"`
	UserJoinName          string `json:"userJoinName"`
	RegistrationStartTime int64  `json:"registrationStartTime"`
	RegistrationEndTime   int64  `json:"registrationEndTime"`
	StartTime             int64  `json:"startTime"`
	// DisplayState: open 当前可预约 / upcoming 即将开放 / waiting 报名未开始（超出显示时长）/ closed 报名已结束或活动已开始
	DisplayState string `json:"displayState"`
}

func arScanActivityOf(row map[string]any, nowMs int64, windowHours int) (AutoReserveScanActivity, bool) {
	dto := arMap(row["poiActivityDTO"])
	if dto == nil {
		return AutoReserveScanActivity{}, false
	}
	id := arAnyStr(dto["activityId"])
	if id == "" {
		id = arAnyStr(row["relationId"])
	}
	if id == "" {
		return AutoReserveScanActivity{}, false
	}
	name := arAnyStr(dto["activityName"])
	if name == "" {
		name = arAnyStr(row["mapName"])
	}
	state, _ := arActivityDisplayState(dto, nowMs, windowHours)
	if state == "" {
		status, _ := arAnyInt(dto["activityStatus"])
		rs := arInt64(dto["registrationStartTime"])
		if status == 0 && rs > nowMs {
			state = "waiting"
		} else {
			state = "closed"
		}
	}
	return AutoReserveScanActivity{
		ActivityID: id, ActivityName: name,
		ActivityStatus: arAnyStr(dto["activityStatus"]), ActivityStatusName: arAnyStr(dto["activityStatusName"]),
		IsWait: arInt64(dto["isWait"]), UserJoin: arInt64(dto["userJoin"]), UserJoinName: arAnyStr(dto["userJoinName"]),
		RegistrationStartTime: arInt64(dto["registrationStartTime"]), RegistrationEndTime: arInt64(dto["registrationEndTime"]),
		StartTime: arInt64(dto["startTime"]), DisplayState: state,
	}, true
}

var arScanStateOrder = map[string]int{"open": 0, "upcoming": 1, "waiting": 2, "closed": 3}

func arSortScanActivities(list []AutoReserveScanActivity) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := arScanStateOrder[list[i].DisplayState], arScanStateOrder[list[j].DisplayState]
		if a != b {
			return a < b
		}
		return list[i].RegistrationStartTime < list[j].RegistrationStartTime
	})
}

func arCollectOrgs(rows []map[string]any, keywords string) []AutoReserveScanOrg {
	return arCollectOrgsAt(rows, keywords, time.Now().UnixMilli(), 24)
}

func arCollectOrgsAt(rows []map[string]any, keywords string, nowMs int64, windowHours int) []AutoReserveScanOrg {
	kw := strings.TrimSpace(keywords)
	idx := map[string]int{}
	seenAct := map[string]bool{}
	out := []AutoReserveScanOrg{}
	for _, row := range rows {
		id := arAnyStr(row["orgId"])
		name := arAnyStr(row["orgName"])
		if id == "" {
			continue
		}
		act, hasAct := arScanActivityOf(row, nowMs, windowHours)
		if i, ok := idx[id]; ok {
			out[i].ActivityCount++
			if hasAct && !seenAct[id+"|"+act.ActivityID] {
				seenAct[id+"|"+act.ActivityID] = true
				out[i].Activities = append(out[i].Activities, act)
			}
			continue
		}
		idx[id] = len(out)
		o := AutoReserveScanOrg{
			OrgID:         id,
			OrgName:       name,
			NameMatch:     kw == "" || strings.Contains(name, kw),
			ActivityCount: 1,
			Activities:    []AutoReserveScanActivity{},
		}
		if hasAct {
			seenAct[id+"|"+act.ActivityID] = true
			o.Activities = append(o.Activities, act)
		}
		out = append(out, o)
	}
	// 园所名匹配的排前面
	sorted := make([]AutoReserveScanOrg, 0, len(out))
	for _, o := range out {
		if o.NameMatch {
			sorted = append(sorted, o)
		}
	}
	for _, o := range out {
		if !o.NameMatch {
			sorted = append(sorted, o)
		}
	}
	for i := range sorted {
		arSortScanActivities(sorted[i].Activities)
	}
	return sorted
}

// arSearchAllRows 监控和活动列表用：不带关键字，翻页取完。
func arSearchAllRows(cfg AutoReserveConfig) ([]map[string]any, error) {
	return arSearchAllRowsAs(cfg, "")
}

func arSearchAllRowsAs(cfg AutoReserveConfig, accountName string) ([]map[string]any, error) {
	res, err := arSearchAllPagesAs(cfg, "", accountName)
	return res.Rows, err
}
