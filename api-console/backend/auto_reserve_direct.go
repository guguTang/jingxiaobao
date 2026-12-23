package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// 到点直接提交：提前组装并记录报名请求，报名开始前 200ms 直接调用报名接口，不再先拉详情。

const (
	arTryFull = "full" // 服务器表示名额已满
)

// arPreparedPayload 提前记录的报名请求（waitingFlag 在提交时决定）。
type arPreparedPayload struct {
	Payload map[string]any
	At      time.Time
}

var (
	arPreparedPayloadMu sync.Mutex
	arPreparedPayloads  = map[string]arPreparedPayload{}
	// 同一活动的准备串行，避免准备定时器和首次提交同时准备、重复上传签字
	arPrepareLocks sync.Map
)

func arPreparedPayloadGet(jobID uint, activityID string) (map[string]any, bool) {
	arPreparedPayloadMu.Lock()
	defer arPreparedPayloadMu.Unlock()
	p, ok := arPreparedPayloads[arPreparedBabyKey(jobID, activityID)]
	if !ok || time.Since(p.At) > arOpenPreparedTTL {
		return nil, false
	}
	return p.Payload, true
}

func arPreparedPayloadPut(jobID uint, activityID string, payload map[string]any) {
	arPreparedPayloadMu.Lock()
	defer arPreparedPayloadMu.Unlock()
	arPreparedPayloads[arPreparedBabyKey(jobID, activityID)] = arPreparedPayload{Payload: payload, At: time.Now()}
}

func arPreparedPayloadDrop(jobID uint, activityID string) {
	arPreparedPayloadMu.Lock()
	defer arPreparedPayloadMu.Unlock()
	delete(arPreparedPayloads, arPreparedBabyKey(jobID, activityID))
}

// arBuildPreparedPayload 开放前拉一次详情，准备签字和宝宝，组装完整报名请求并记录。
// 返回 stop=true 表示缺配置或签字不可用。演练模式不上传签字（用演练占位）。
func arBuildPreparedPayload(jobID uint, account string, cfg AutoReserveConfig, t arOpenTarget) (map[string]any, string) {
	lockAny, _ := arPrepareLocks.LoadOrStore(arPreparedBabyKey(jobID, t.ActivityID), &sync.Mutex{})
	lock := lockAny.(*sync.Mutex)
	lock.Lock()
	defer lock.Unlock()
	if p, ok := arPreparedPayloadGet(jobID, t.ActivityID); ok {
		return p, ""
	}
	var payload map[string]any
	result := arTryFailed
	detail, err := arFetchDetailAsFn(t.ActivityID, account)
	if err != nil {
		appendJobLog(jobID, AutoReserveLogEntry{Level: "warn", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName, Message: "开放前记录报名请求：拉详情失败：" + err.Error(), DryRun: cfg.DryRun})
		return payload, result
	}
	arLimitDetailPut(t.ActivityID, detail)
	if bad, why := arPeopleLimitMismatch(cfg.peopleLimits(), detail); bad {
		appendJobLog(jobID, AutoReserveLogEntry{Level: "skip", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName, Message: "不符合监控范围的人员限制，不记录报名请求：" + why, DryRun: cfg.DryRun})
		result = arTryLimitMismatch
		return payload, result
	}
	files := arActivityAttachments(detail)
	needSign := false
	for _, f := range files {
		if arAttachmentSignType(f) == 1 {
			needSign = true
			break
		}
	}
	viewHasSig := false
	if v, _, err := getAutoReserveJob(jobID); err == nil && v != nil {
		viewHasSig = v.HasSignature
	}
	miss := arMissingConfigForJob(cfg, needSign, viewHasSig)
	if strings.TrimSpace(cfg.ContactPhone) == "" {
		miss = append(miss, "联系电话")
	}
	if strings.TrimSpace(cfg.Address) == "" {
		miss = append(miss, "家庭详细住址")
	}
	if len(miss) > 0 {
		appendJobLog(jobID, AutoReserveLogEntry{Level: "fail", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName, Message: "开放前记录报名请求失败，缺配置：" + strings.Join(miss, "、"), DryRun: cfg.DryRun})
		result = arTryStop
		return payload, result
	}
	babyIDs := []any{}
	if arNeedsBaby(detail) {
		if ids, ok := arPreparedBabyGet(jobID, t.ActivityID); ok {
			babyIDs = ids
		} else {
			babies, err := arFetchBabiesAs(arAnyStr(detail["id"]), arAnyStr(detail["suitableAge"]), account)
			if err != nil {
				appendJobLog(jobID, AutoReserveLogEntry{Level: "warn", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName, Message: "开放前记录报名请求：宝宝列表失败：" + err.Error(), DryRun: cfg.DryRun})
				return payload, result
			}
			id, reason := arFirstSelectableBabyID(babies)
			if id == nil {
				appendJobLog(jobID, AutoReserveLogEntry{Level: "warn", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName, Message: "开放前记录报名请求：" + reason, DryRun: cfg.DryRun})
				return payload, result
			}
			babyIDs = []any{id}
			arPreparedBabyPut(jobID, t.ActivityID, babyIDs)
		}
	}
	sigURL := ""
	var ocrResult any
	if needSign {
		if u, ocr, ok := arPreparedSigGet(jobID, cfg.ContactName); ok && !cfg.DryRun {
			sigURL, ocrResult = u, ocr
		} else {
			u, ocr, err := arUploadAndOCRSignatureForJob(jobID, account, cfg.ContactName, cfg.DryRun)
			if err != nil {
				appendJobLog(jobID, AutoReserveLogEntry{Level: "warn", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName, Message: "开放前记录报名请求：签字失败：" + err.Error(), DryRun: cfg.DryRun})
				return payload, result
			}
			sigURL, ocrResult = u, ocr
			if !cfg.DryRun {
				arPreparedSigPut(jobID, cfg.ContactName, u, ocr)
			}
		}
	}
	atts, err := arBuildAttachmentList(files, sigURL, ocrResult)
	if err != nil {
		appendJobLog(jobID, AutoReserveLogEntry{Level: "warn", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName, Message: "开放前记录报名请求：" + err.Error(), DryRun: cfg.DryRun})
		result = arTryStop
		return payload, result
	}
	activityID := detail["id"]
	if activityID == nil {
		activityID = t.ActivityID
	}
	payload = map[string]any{
		"activityId": activityID, "babyIdList": babyIDs,
		"contactName": cfg.ContactName, "contactPhone": cfg.ContactPhone,
		"parentIdentityList": cfg.ParentIdentityList, "district": cfg.District,
		"provId": cfg.ProvID, "cityId": cfg.CityID, "areaId": cfg.AreaID, "streetId": cfg.StreetID,
		"address": cfg.Address, "waitingFlag": false, "attachmentList": atts,
	}
	arPreparedPayloadPut(jobID, t.ActivityID, payload)
	result = arTrySubmitted
	if payload != nil {
		appendJobLog(jobID, AutoReserveLogEntry{Level: "info", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName,
			Message: "已提前记录报名请求，到报名开始前直接提交", PayloadSummary: arPayloadSummary(payload), DryRun: cfg.DryRun})
	}
	return payload, result
}

// arOpenSubmitFunc 可在测试中替换。
var arOpenSubmitFunc = arOpenSubmitPrepared

// arOpenSubmitPrepared 直接提交已记录的报名请求，不拉详情。不检查、不记录熔断。
func arOpenSubmitPrepared(jobID uint, account string, cfg AutoReserveConfig, t arOpenTarget, waiting bool) string {
	if jobShouldSkip(jobID, t.ActivityID, cfg.DryRun) {
		return arTrySkipped
	}
	if l := cfg.peopleLimits(); l.active() {
		d := arLimitDetailForAs(t.ActivityID, account)
		if d == nil {
			// 详情暂时拉不到：本次不提交，继续重试
			return arTryFailed
		}
		if bad, why := arPeopleLimitMismatch(l, d); bad {
			appendJobLog(jobID, AutoReserveLogEntry{Level: "skip", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName, Message: "不符合监控范围的人员限制，不直接提交：" + why, DryRun: cfg.DryRun})
			arPreparedPayloadDrop(jobID, t.ActivityID)
			return arTryClosed
		}
	}
	payload, _ := arPreparedPayloadGet(jobID, t.ActivityID)
	if payload == nil {
		var st string
		payload, st = arBuildPreparedPayload(jobID, account, cfg, t)
		if payload == nil {
			if st == arTryStop {
				return arTryStop
			}
			if st == arTryLimitMismatch {
				return arTryClosed
			}
			return arTryFailed
		}
	}
	body := map[string]any{}
	for k, v := range payload {
		body[k] = v
	}
	body["waitingFlag"] = waiting
	summary := arPayloadSummary(body)
	if cfg.DryRun {
		appendJobLog(jobID, AutoReserveLogEntry{Level: "success", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName, Waiting: waiting, DryRun: true,
			Message: "演练成功：已组装报名请求，未真实提交（dryRun）", PayloadSummary: summary})
		jobMarkDrySeen(jobID, t.ActivityID)
		return arTrySubmitted
	}
	outcome := arTryFailed
	_, rec, err := findTemplateByPath("activity/register")
	if err != nil {
		outcome = arTryStop
		return outcome
	}
	b, _ := json.Marshal(body)
	bs := string(b)
	status, text, sendErr := arProxySavedAs(rec, "POST", rec.URL, &bs, 20*time.Second, account)
	if sendErr != nil {
		outcome = arTryFailed
		return outcome
	}
	var parsed map[string]any
	_ = json.Unmarshal([]byte(text), &parsed)
	code := arAnyStr(arMap(parsed["status"])["code"])
	desc := arAnyStr(arMap(parsed["status"])["desc"])
	if status >= 200 && status < 300 && (code == "200" || code == "") {
		msg := "报名成功："
		if waiting {
			msg = "候补成功："
		}
		appendJobLog(jobID, AutoReserveLogEntry{Level: "success", ActivityID: t.ActivityID, ActivityName: t.Name, OrgID: t.OrgID, OrgName: t.OrgName, Waiting: waiting, Message: msg + desc, PayloadSummary: summary})
		jobMarkDone(jobID, t.ActivityID, "registered")
		arBreakerRecordSuccess(jobID, t.ActivityID)
		outcome = arTrySubmitted
		return outcome
	}
	switch {
	case arRegisterAlreadyDesc(desc):
		outcome = arTryClosed
	case !waiting && arRegisterFullDesc(desc):
		outcome = arTryFull
	case arRegisterNotStartedDesc(desc):
		outcome = arTryNotYet
	default:
		outcome = arTryFailed
	}
	_ = fmt.Sprint(code)
	return outcome
}

// arRegisterFullDesc 服务器拒绝原因是否表示名额已满。
// 依据：现有抓包里报名接口只有成功样例（desc=报名成功），没有「已满」的失败样例；
// 这里只按常见字样「已满」「满员」「名额不足」判断。判断不到时由调用方在开始后交替尝试候补。
func arRegisterFullDesc(desc string) bool {
	for _, k := range []string{"已满", "满员", "名额不足", "人数已达上限"} {
		if strings.Contains(desc, k) {
			return true
		}
	}
	return false
}

// arRegisterAlreadyDesc 是否表示本人已报名或已候补，此时不能再提交候补。
func arRegisterAlreadyDesc(desc string) bool {
	for _, k := range []string{"已报名", "已经报名", "重复报名", "已预约", "候补中", "已候补"} {
		if strings.Contains(desc, k) {
			return true
		}
	}
	return false
}

// arOpenPrepareAndRecord 开放前准备：保留签字、宝宝准备，并提前组装、记录报名请求。
func arOpenPrepareAndRecord(jobID uint, t arOpenTarget) {
	view, err := arOpenLoadFunc(jobID)
	if err != nil || view == nil || !view.Enabled {
		return
	}
	cfg := jobViewToConfig(*view)
	if jobShouldSkip(jobID, t.ActivityID, cfg.DryRun) {
		return
	}
	arBuildPreparedPayload(jobID, view.AccountName, cfg, t)
}
