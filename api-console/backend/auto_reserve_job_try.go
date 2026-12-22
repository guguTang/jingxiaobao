package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// 尝试预约的结果代码（供到点直接预约判断是否需要短间隔复查）
const (
	arTrySubmitted = "submitted"
	arTryNotYet    = "not_yet" // 详情显示未到报名时间
	arTrySkipped   = "skipped" // 已处理、熔断、演练已看过、配置缺失等
	arTryFailed    = "failed"
	arTryClosed    = "closed" // 不可预约
	arTryStop      = "stop"   // 缺配置、签字不可用等，快速重试也不会成功

	// 仅到点快速扫描使用
	arTryEarlySubmitted = "early_submitted" // 本地仍显示未到报名时间，但已进入提前窗口并提交，服务器接受
	arTryEarlyRejected  = "early_rejected"  // 本地仍显示未到报名时间，提前/刚开放时提交被服务器拒绝
)

// arTryOptions 到点快速扫描的选项。普通轮询使用零值。
type arTryOptions struct {
	// 快速扫描：使用开放前准备好的签字和宝宝，失败不计入熔断
	Fast bool
	// 不逐次写失败/跳过日志（成功仍写）
	Quiet bool
	// 本地仍判断「未到报名时间」时也提交报名（已进入报名开始前的提前窗口）
	AllowEarlySubmit bool
	// 忽略已有熔断
	IgnoreBreaker bool
}

func arTryReserveJob(jobID uint, account string, cfg AutoReserveConfig, activityID, activityName, orgID, orgName string) {
	arTryReserveJobOutcome(jobID, account, cfg, activityID, activityName, orgID, orgName)
}

func arTryReserveJobOutcome(jobID uint, account string, cfg AutoReserveConfig, activityID, activityName, orgID, orgName string) string {
	return arTryReserveJobWithOptions(jobID, account, cfg, activityID, activityName, orgID, orgName, arTryOptions{})
}

func arTryReserveJobWithOptions(jobID uint, account string, cfg AutoReserveConfig, activityID, activityName, orgID, orgName string, opt arTryOptions) string {
	outcome := arTrySkipped
	logIt := func(e AutoReserveLogEntry) {
		if opt.Quiet && e.Level != "success" {
			return
		}
		appendJobLog(jobID, e)
	}
	recordFail := func(reason string) {
		if opt.Fast {
			// 快速扫描期间的失败不计入熔断，避免开放瞬间被熔断挡住
			return
		}
		arBreakerRecordFailure(jobID, activityID, activityName, orgID, orgName, reason, false)
	}
	arWithProxyAccount(account, jobID, func() {
		// 已正式处理（报名成功或永久不可约）的活动不再报名
		if jobShouldSkip(jobID, activityID, cfg.DryRun) {
			return
		}
		// 熔断中的活动：跳过详情、签字上传和报名提交，不写日志（熔断时已写过一次）
		if !cfg.DryRun && !opt.IgnoreBreaker && arBreakerSkip(jobID, activityID, time.Now()) {
			return
		}
		detail, err := arFetchDetail(activityID)
		if err != nil {
			logIt(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Message: "拉详情失败：" + err.Error(), DryRun: cfg.DryRun})
			outcome = arTryFailed
			return
		}
		arLimitDetailPut(activityID, detail)
		if bad, why := arPeopleLimitMismatch(cfg.peopleLimits(), detail); bad {
			logIt(AutoReserveLogEntry{Level: "skip", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Message: "不符合监控范围的人员限制，不预约：" + why, DryRun: cfg.DryRun})
			outcome = arTryClosed
			return
		}
		mode := arRegisterModeOf(detail)
		early := false
		if !mode.CanSubmit && opt.AllowEarlySubmit && mode.Reason == "未到报名时间" {
			// 提前窗口：本地时间还没到报名开始，但本机时钟可能比服务器慢，直接提交由服务器判断
			early = true
			mode.CanSubmit = true
		}
		if !mode.CanSubmit {
			permanent := arPermanentSkip(mode.Reason)
			msg := "不可预约：" + mode.Reason
			if permanent {
				msg += "（以后不再尝试）"
			} else {
				msg += "（暂时不可约，下一轮再看）"
			}
			logIt(AutoReserveLogEntry{Level: "skip", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Waiting: mode.Waiting, Message: msg, DryRun: cfg.DryRun})
			if permanent {
				jobMarkDone(jobID, activityID, "closed")
			}
			if mode.Reason == "未到报名时间" {
				outcome = arTryNotYet
			} else {
				outcome = arTryClosed
			}
			return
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
			logIt(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Waiting: mode.Waiting, Message: "缺配置：" + strings.Join(miss, "、"), DryRun: cfg.DryRun})
			outcome = arTryStop
			return
		}
		babyIDs := []any{}
		if arNeedsBaby(detail) {
			if ids, ok := arPreparedBabyGet(jobID, activityID); opt.Fast && ok {
				babyIDs = ids
			} else {
				babies, err := arFetchBabies(arAnyStr(detail["id"]), arAnyStr(detail["suitableAge"]))
				if err != nil {
					logIt(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Message: "宝宝列表失败：" + err.Error(), DryRun: cfg.DryRun})
					outcome = arTryFailed
					return
				}
				id, reason := arFirstSelectableBabyID(babies)
				if id == nil {
					logIt(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Message: reason, DryRun: cfg.DryRun})
					outcome = arTryFailed
					return
				}
				babyIDs = []any{id}
				if opt.Fast {
					arPreparedBabyPut(jobID, activityID, babyIDs)
				}
			}
		}
		sigURL := ""
		var ocrResult any
		if needSign {
			u, ocr, cached := "", any(nil), false
			if opt.Fast && !cfg.DryRun {
				u, ocr, cached = arPreparedSigGet(jobID, cfg.ContactName)
			}
			var err error
			if !cached {
				u, ocr, err = arUploadAndOCRSignatureForJob(jobID, cfg.ContactName, cfg.DryRun)
			}
			if err == nil && opt.Fast && !cfg.DryRun && !cached {
				arPreparedSigPut(jobID, cfg.ContactName, u, ocr)
			}
			if err != nil {
				logIt(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Message: "签字失败：" + err.Error(), DryRun: cfg.DryRun})
				outcome = arTryFailed
				return
			}
			sigURL = u
			ocrResult = ocr
		}
		atts, err := arBuildAttachmentList(files, sigURL, ocrResult)
		if err != nil {
			logIt(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Message: err.Error(), DryRun: cfg.DryRun})
			outcome = arTryFailed
			return
		}
		payload := map[string]any{
			"activityId": detail["id"], "babyIdList": babyIDs,
			"contactName": cfg.ContactName, "contactPhone": cfg.ContactPhone,
			"parentIdentityList": cfg.ParentIdentityList, "district": cfg.District,
			"provId": cfg.ProvID, "cityId": cfg.CityID, "areaId": cfg.AreaID, "streetId": cfg.StreetID,
			"address": cfg.Address, "waitingFlag": mode.Waiting, "attachmentList": atts,
		}
		summary := arPayloadSummary(payload)
		if cfg.DryRun {
			appendJobLog(jobID, AutoReserveLogEntry{
				Level: "success", ActivityID: activityID, ActivityName: activityName,
				OrgID: orgID, OrgName: orgName, Waiting: mode.Waiting, DryRun: true,
				Message: "演练成功：已组装报名请求，未真实提交（dryRun）", PayloadSummary: summary,
			})
			jobMarkDrySeen(jobID, activityID)
			outcome = arTrySubmitted
			return
		}
		it, rec, err := findTemplateByPath("activity/register")
		if err != nil {
			appendJobLog(jobID, AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, Message: err.Error(), DryRun: false})
			outcome = arTryFailed
			return
		}
		_ = it
		bodyBytes, _ := json.Marshal(payload)
		body := string(bodyBytes)
		status, text, sendErr := arProxySaved(rec, "POST", rec.URL, &body, 20*time.Second)
		if sendErr != nil {
			logIt(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Waiting: mode.Waiting, Message: "报名请求失败：" + sendErr.Error(), PayloadSummary: summary})
			recordFail("请求失败")
			outcome = arTryFailed
			return
		}
		var parsed map[string]any
		_ = json.Unmarshal([]byte(text), &parsed)
		code := arAnyStr(arMap(parsed["status"])["code"])
		desc := arAnyStr(arMap(parsed["status"])["desc"])
		if status >= 200 && status < 300 && (code == "200" || code == "") {
			appendJobLog(jobID, AutoReserveLogEntry{Level: "success", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Waiting: mode.Waiting, Message: "报名成功：" + desc, PayloadSummary: summary})
			jobMarkDone(jobID, activityID, "registered")
			arBreakerRecordSuccess(jobID, activityID)
			outcome = arTrySubmitted
			if early {
				outcome = arTryEarlySubmitted
			}
			return
		}
		failMsg := fmt.Sprintf("报名失败 HTTP %d code=%s desc=%s", status, code, desc)
		if early {
			logIt(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Waiting: mode.Waiting, Message: "提前窗口提交未成功：" + failMsg, PayloadSummary: summary})
			outcome = arTryEarlyRejected
			return
		}
		logIt(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Waiting: mode.Waiting, Message: failMsg, PayloadSummary: summary})
		if arRegisterNotStartedDesc(desc) {
			outcome = arTryNotYet
			return
		}
		recordFail(failMsg)
		outcome = arTryFailed
	})
	return outcome
}

func arUploadAndOCRSignatureForJob(jobID uint, contactName string, dryRun bool) (string, any, error) {
	if dryRun {
		return "https://dry-run.local/auto-reserve-signature.png", "", nil
	}
	var row DBAutoReserveJob
	if err := db().First(&row, "id = ?", jobID).Error; err != nil || len(row.SignatureImage) == 0 {
		return "", nil, fmt.Errorf("任务没有签字图片")
	}
	pngDataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(row.SignatureImage)
	sigURL, err := arDoSignatureUpload(pngDataURL)
	if err != nil {
		return "", nil, err
	}
	same, ocrResult, err := arDoSignatureOCR(contactName, sigURL)
	if err != nil {
		return "", nil, err
	}
	if !same {
		return "", nil, fmt.Errorf("签名识别与家长姓名不一致")
	}
	return sigURL, ocrResult, nil
}

func arRefreshActivityListForJob(jobID uint, cfg AutoReserveConfig, rows []map[string]any) {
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
			ActivityID: id, ActivityName: name, OrgID: orgID, OrgName: arAnyStr(row["orgName"]),
			ActivityStatus: arAnyStr(dto["activityStatus"]), ActivityStatusName: arAnyStr(dto["activityStatusName"]),
			IsWait: arInt64(dto["isWait"]), IsWaitName: arAnyStr(dto["isWaitName"]),
			UserJoin: arInt64(dto["userJoin"]), UserJoinName: arAnyStr(dto["userJoinName"]),
			RegistrationStartTime: arInt64(dto["registrationStartTime"]), RegistrationEndTime: arInt64(dto["registrationEndTime"]),
			StartTime: arInt64(dto["startTime"]), DisplayState: state, OpensInMinutes: mins,
			Processed: jobIsDone(jobID, id),
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].DisplayState != items[j].DisplayState {
			return items[i].DisplayState == "open"
		}
		return items[i].RegistrationStartTime < items[j].RegistrationStartTime
	})
	snap := autoReserveActivitySnapshot{
		ScannedAt: now.Format("2006-01-02 15:04:05"), UpcomingWindowHours: hours, RowCount: len(rows), Items: items,
		OrgActivities: arOrgActivitiesFromRows(rows, orgSet, nowMs, hours),
	}
	b, _ := json.Marshal(snap)
	_ = db().Save(&DBAutoReserveActivity{JobID: jobID, PayloadJSON: string(b), UpdatedAt: now}).Error
}

func loadJobActivitySnapshot(jobID uint) autoReserveActivitySnapshot {
	var row DBAutoReserveActivity
	if err := db().First(&row, "job_id = ?", jobID).Error; err != nil {
		return autoReserveActivitySnapshot{Items: []AutoReserveActivityItem{}}
	}
	var snap autoReserveActivitySnapshot
	_ = json.Unmarshal([]byte(row.PayloadJSON), &snap)
	if snap.Items == nil {
		snap.Items = []AutoReserveActivityItem{}
	}
	return snap
}

// 每个园所在快照里最多保存的相关活动条数
const arOrgActivitiesPerOrg = 30

// arOrgActivitiesFromRows 把本轮搜索结果按园所分组，得到每个园所的相关活动。只保留监控园所；未选园所时保留全部。
func arOrgActivitiesFromRows(rows []map[string]any, orgSet map[string]bool, nowMs int64, hours int) map[string][]AutoReserveScanActivity {
	out := map[string][]AutoReserveScanActivity{}
	seen := map[string]bool{}
	for _, row := range rows {
		orgID := arAnyStr(row["orgId"])
		if orgID == "" {
			continue
		}
		if len(orgSet) > 0 && !orgSet[orgID] {
			continue
		}
		act, ok := arScanActivityOf(row, nowMs, hours)
		if !ok || seen[orgID+"|"+act.ActivityID] {
			continue
		}
		seen[orgID+"|"+act.ActivityID] = true
		out[orgID] = append(out[orgID], act)
	}
	for k, list := range out {
		arSortScanActivities(list)
		if len(list) > arOrgActivitiesPerOrg {
			list = list[:arOrgActivitiesPerOrg]
		}
		out[k] = list
	}
	return out
}

// arRegisterNotStartedDesc 服务器拒绝原因是否表示报名尚未开始。这类失败不计入熔断。
func arRegisterNotStartedDesc(desc string) bool {
	for _, k := range []string{"未到报名", "尚未开始", "报名未开始", "未开始报名", "不在报名时间", "未到预约", "报名时间未到", "未开放"} {
		if strings.Contains(desc, k) {
			return true
		}
	}
	return false
}
