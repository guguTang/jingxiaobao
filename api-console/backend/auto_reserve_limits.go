package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 自动预约 · 监控范围里的人员限制（孩子年龄 / 孩子人数 / 家长人数）。
//
//   - 孩子年龄：活动适龄范围包含该年龄才符合，边界包含在内。适龄取详情的 suitableAge（实际格式如 "1_3"、"0_3"），
//     为空时再看 suitableAgeDesc（如 "1-3岁"）。
//   - 孩子人数：活动 maxBabiesPerFamily >= 填写的孩子人数才符合。
//   - 家长人数：活动 maxParentsPerFamily >= 填写的家长人数才符合。
//   - 某一项没填（null）就没有这一项限制。
//   - 填了限制、但活动缺少对应字段或字段无法解析时，不算符合（不能确认满足限制的活动不预约）。
//     家长课堂、家长沙龙的详情通常没有 maxBabiesPerFamily（这类活动不需要选宝宝），填了孩子人数时它们不符合。

// arPeopleLimits 任务配置里的三项限制，nil 表示不限制。
type arPeopleLimits struct {
	ChildAge    *float64
	BabyCount   *int
	ParentCount *int
}

func (l arPeopleLimits) active() bool {
	return l.ChildAge != nil || l.BabyCount != nil || l.ParentCount != nil
}

func (l arPeopleLimits) sig() string {
	f := func(p *float64) string {
		if p == nil {
			return "-"
		}
		return strconv.FormatFloat(*p, 'f', -1, 64)
	}
	i := func(p *int) string {
		if p == nil {
			return "-"
		}
		return strconv.Itoa(*p)
	}
	return f(l.ChildAge) + "/" + i(l.BabyCount) + "/" + i(l.ParentCount)
}

func (c AutoReserveConfig) peopleLimits() arPeopleLimits {
	return arPeopleLimits{ChildAge: c.LimitChildAge, BabyCount: c.LimitBabyCount, ParentCount: c.LimitParentCount}
}

func (v AutoReserveJobView) peopleLimits() arPeopleLimits {
	return arPeopleLimits{ChildAge: v.LimitChildAge, BabyCount: v.LimitBabyCount, ParentCount: v.LimitParentCount}
}

// arValidatePeopleLimits 保存前检查：年龄 0–18 岁，人数不小于 0。
func arValidatePeopleLimits(v AutoReserveJobView) error {
	if v.LimitChildAge != nil && (*v.LimitChildAge < 0 || *v.LimitChildAge > 18) {
		return fmt.Errorf("孩子年龄需在 0 到 18 岁之间")
	}
	if v.LimitBabyCount != nil && (*v.LimitBabyCount < 0 || *v.LimitBabyCount > 100) {
		return fmt.Errorf("孩子人数需在 0 到 100 之间")
	}
	if v.LimitParentCount != nil && (*v.LimitParentCount < 0 || *v.LimitParentCount > 100) {
		return fmt.Errorf("家长人数需在 0 到 100 之间")
	}
	return nil
}

var (
	arAgeRangeRe  = regexp.MustCompile("(\\d+(?:\\.\\d+)?)\\s*[_\\-–—~～至到]\\s*(\\d+(?:\\.\\d+)?)")
	arAgeSingleRe = regexp.MustCompile("^\\s*(\\d+(?:\\.\\d+)?)\\s*岁?\\s*$")
)

// arParseSuitableAge 解析适龄范围，返回下限、上限（岁）。
func arParseSuitableAge(s string) (float64, float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, 0, false
	}
	if m := arAgeRangeRe.FindStringSubmatch(s); m != nil {
		lo, e1 := strconv.ParseFloat(m[1], 64)
		hi, e2 := strconv.ParseFloat(m[2], 64)
		if e1 == nil && e2 == nil {
			if lo > hi {
				lo, hi = hi, lo
			}
			return lo, hi, true
		}
	}
	if m := arAgeSingleRe.FindStringSubmatch(s); m != nil {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil {
			return v, v, true
		}
	}
	return 0, 0, false
}

func arDetailAgeRange(detail map[string]any) (float64, float64, bool) {
	if lo, hi, ok := arParseSuitableAge(arAnyStr(detail["suitableAge"])); ok {
		return lo, hi, true
	}
	return arParseSuitableAge(arAnyStr(detail["suitableAgeDesc"]))
}

// arPeopleLimitMismatch 详情是否不满足限制。返回 (不符合, 原因)。detail 为 nil 表示详情未知。
func arPeopleLimitMismatch(l arPeopleLimits, detail map[string]any) (bool, string) {
	if !l.active() {
		return false, ""
	}
	if detail == nil {
		return true, "无法获取活动详情，不能确认是否满足人员限制"
	}
	if l.ChildAge != nil {
		lo, hi, ok := arDetailAgeRange(detail)
		if !ok {
			return true, "活动没有可识别的适龄范围"
		}
		a := *l.ChildAge
		if a < lo || a > hi {
			return true, fmt.Sprintf("孩子年龄 %s 岁不在适龄 %s-%s 岁内", arFmtNum(a), arFmtNum(lo), arFmtNum(hi))
		}
	}
	if l.BabyCount != nil {
		if detail["maxBabiesPerFamily"] == nil {
			return true, "活动没有最多孩子人数（maxBabiesPerFamily）"
		}
		n, ok := arAnyInt(detail["maxBabiesPerFamily"])
		if !ok {
			return true, "活动的最多孩子人数（maxBabiesPerFamily）无法识别"
		}
		if n < int64(*l.BabyCount) {
			return true, fmt.Sprintf("活动最多孩子人数 %d，少于要求的 %d", n, *l.BabyCount)
		}
	}
	if l.ParentCount != nil {
		if detail["maxParentsPerFamily"] == nil {
			return true, "活动没有最多家长人数（maxParentsPerFamily）"
		}
		n, ok := arAnyInt(detail["maxParentsPerFamily"])
		if !ok {
			return true, "活动的最多家长人数（maxParentsPerFamily）无法识别"
		}
		if n < int64(*l.ParentCount) {
			return true, fmt.Sprintf("活动最多家长人数 %d，少于要求的 %d", n, *l.ParentCount)
		}
	}
	return false, ""
}

func arFmtNum(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// 详情里用于判断限制的字段缓存，避免每轮都重新拉详情。
type arLimitDetailEntry struct {
	detail map[string]any
	at     time.Time
}

const arLimitDetailTTL = 30 * time.Minute

var (
	arLimitDetailMu    sync.Mutex
	arLimitDetailCache = map[string]arLimitDetailEntry{}
	// 可在测试中替换
	arLimitFetchDetail = func(activityID, account string) (map[string]any, error) {
		return arFetchDetailAsFn(activityID, account)
	}
)

func arLimitDetailPut(activityID string, detail map[string]any) {
	if activityID == "" || detail == nil {
		return
	}
	keep := map[string]any{}
	for _, k := range []string{"suitableAge", "suitableAgeDesc", "maxBabiesPerFamily", "maxParentsPerFamily", "activityType"} {
		if v, ok := detail[k]; ok {
			keep[k] = v
		}
	}
	arLimitDetailMu.Lock()
	arLimitDetailCache[activityID] = arLimitDetailEntry{detail: keep, at: time.Now()}
	arLimitDetailMu.Unlock()
}

func arLimitDetailGet(activityID string) map[string]any {
	arLimitDetailMu.Lock()
	defer arLimitDetailMu.Unlock()
	e, ok := arLimitDetailCache[activityID]
	if !ok || time.Since(e.at) > arLimitDetailTTL {
		return nil
	}
	return e.detail
}

// arLimitDetailFor 取活动详情（优先缓存）；拉不到返回 nil。调用方负责设置账号。
func arLimitDetailFor(activityID string) map[string]any {
	if d := arLimitDetailGet(activityID); d != nil {
		return d
	}
	return arLimitDetailForAs(activityID, "")
}

func arLimitDetailForAs(activityID, account string) map[string]any {
	if d := arLimitDetailGet(activityID); d != nil {
		return d
	}
	d, err := arLimitFetchDetail(activityID, account)
	if err != nil || d == nil {
		return nil
	}
	arLimitDetailPut(activityID, d)
	return arLimitDetailGet(activityID)
}

// arPeopleLimitMatchIDs 对一批活动判断是否满足限制。没有限制时全部为 true。
// 需要拉详情时并发请求（最多 6 个），并在任务账号下请求。
func arPeopleLimitMatchIDs(l arPeopleLimits, account string, jobID uint, ids []string) map[string]bool {
	out := map[string]bool{}
	if !l.active() {
		for _, id := range ids {
			out[id] = true
		}
		return out
	}
	var mu sync.Mutex
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if d := arLimitDetailGet(id); d != nil {
			bad, _ := arPeopleLimitMismatch(l, d)
			mu.Lock()
			out[id] = !bad
			mu.Unlock()
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(id string) {
			defer wg.Done()
			defer func() { <-sem }()
			d := arLimitDetailForAs(id, account)
			bad, _ := arPeopleLimitMismatch(l, d)
			mu.Lock()
			out[id] = !bad
			mu.Unlock()
		}(id)
	}
	wg.Wait()
	return out
}

func arRowActivityID(row map[string]any) string {
	dto := arMap(row["poiActivityDTO"])
	id := arAnyStr(dto["activityId"])
	if id == "" {
		id = arAnyStr(row["relationId"])
	}
	return id
}

// arFilterRowsByPeopleLimits 去掉不满足人员限制的搜索结果行。没有限制时原样返回。
func arFilterRowsByPeopleLimits(cfg AutoReserveConfig, account string, jobID uint, rows []map[string]any) []map[string]any {
	l := cfg.peopleLimits()
	if !l.active() {
		return rows
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, arRowActivityID(row))
	}
	ok := arPeopleLimitMatchIDs(l, account, jobID, ids)
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if ok[arRowActivityID(row)] {
			out = append(out, row)
		}
	}
	return out
}

// arFilterSnapshotByPeopleLimits 读取活动列表时按当前配置再过滤一次，保存限制后立刻生效。
func arFilterSnapshotByPeopleLimits(jobID uint, snap autoReserveActivitySnapshot) autoReserveActivitySnapshot {
	view, _, err := getAutoReserveJob(jobID)
	if err != nil || view == nil {
		return snap
	}
	l := view.peopleLimits()
	if !l.active() {
		return snap
	}
	ids := []string{}
	for _, it := range snap.Items {
		ids = append(ids, it.ActivityID)
	}
	for _, list := range snap.OrgActivities {
		for _, a := range list {
			ids = append(ids, a.ActivityID)
		}
	}
	ok := arPeopleLimitMatchIDs(l, view.AccountName, jobID, ids)
	items := make([]AutoReserveActivityItem, 0, len(snap.Items))
	for _, it := range snap.Items {
		if ok[it.ActivityID] {
			items = append(items, it)
		}
	}
	snap.Items = items
	if snap.OrgActivities != nil {
		m := map[string][]AutoReserveScanActivity{}
		for org, list := range snap.OrgActivities {
			kept := []AutoReserveScanActivity{}
			for _, a := range list {
				if ok[a.ActivityID] {
					kept = append(kept, a)
				}
			}
			m[org] = kept
		}
		snap.OrgActivities = m
	}
	return snap
}

// arPeopleLimitCheckActivity 单个活动是否满足限制（提交前检查）。返回 (不符合, 原因)。
func arPeopleLimitCheckActivity(l arPeopleLimits, activityID, account string) (bool, string) {
	if !l.active() {
		return false, ""
	}
	return arPeopleLimitMismatch(l, arLimitDetailForAs(activityID, account))
}

// arApplyPeopleLimitsToScanOrgs 扫描园所结果里，去掉不满足人员限制的相关活动；园所列表不变。
func arApplyPeopleLimitsToScanOrgs(cfg AutoReserveConfig, account string, jobID uint, orgs []AutoReserveScanOrg) {
	l := cfg.peopleLimits()
	if !l.active() {
		return
	}
	ids := []string{}
	for _, o := range orgs {
		for _, a := range o.Activities {
			ids = append(ids, a.ActivityID)
		}
	}
	ok := arPeopleLimitMatchIDs(l, account, jobID, ids)
	for i := range orgs {
		kept := []AutoReserveScanActivity{}
		for _, a := range orgs[i].Activities {
			if ok[a.ActivityID] {
				kept = append(kept, a)
			}
		}
		orgs[i].Activities = kept
	}
}

// arTryLimitMismatch 开放前准备时发现活动不符合人员限制。
const arTryLimitMismatch = "limit_mismatch"
