package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"
)

// 自动预约监控调度：按配置轮询搜索，过滤园所/区域，发现可预约活动后组装并（可选）提交报名。

type autoReserveMonitor struct {
	mu        sync.Mutex
	running   bool
	stopCh    chan struct{}
	lastTick  string
	lastError string
	tickCount int
}

// 任务请求必须显式带上该任务的登录身份。以前用全局 arProxyAccount，并用不可重入的
// arProxyAccountMu 包住整段回调；回调里再调 arFetchDetail 会再次加同一把锁，监控循环
// 会永久卡住，到点直接提交也会堵在这把锁上。账号改为沿调用链传递后，普通轮询和到点
// 提交可以并行，互不等待对方的网络请求。

func arProxySaved(rec *Record, method, rawURL string, body *string, timeout time.Duration) (int, string, error) {
	return arProxySavedAs(rec, method, rawURL, body, timeout, "")
}

func arProxySavedAs(rec *Record, method, rawURL string, body *string, timeout time.Duration, account string) (int, string, error) {
	return proxySavedAs(rec, method, rawURL, body, timeout, account)
}

var arMonitor = &autoReserveMonitor{}

func (m *autoReserveMonitor) status() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := arStore.getConfig()
	return map[string]any{
		"loopRunning":  m.running,
		"enabled":      cfg.Enabled,
		"dryRun":       cfg.DryRun,
		"intervalSec":  cfg.IntervalSeconds,
		"lastTick":     m.lastTick,
		"lastError":    m.lastError,
		"tickCount":    m.tickCount,
		"hasSignature": arStore.hasSignatureFile(),
		"doneCount":    len(arStore.doneSnapshot()),
	}
}

func (s *autoReserveStore) doneSnapshot() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for k, v := range s.done {
		out[k] = v
	}
	return out
}

func (m *autoReserveMonitor) ensureLoop() {
	cfg := arStore.getConfig()
	m.mu.Lock()
	defer m.mu.Unlock()
	if cfg.Enabled && !m.running {
		m.stopCh = make(chan struct{})
		m.running = true
		go m.loop(m.stopCh)
		return
	}
	if !cfg.Enabled && m.running {
		close(m.stopCh)
		m.running = false
	}
}

func (m *autoReserveMonitor) forceStop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running {
		close(m.stopCh)
		m.running = false
	}
}

func (m *autoReserveMonitor) loop(stop <-chan struct{}) {
	arStore.appendLog(AutoReserveLogEntry{Level: "info", Message: "监控已开始"})
	for {
		cfg := arStore.getConfig()
		sec := cfg.IntervalSeconds
		if sec < 15 {
			sec = 15
		}
		m.runOnce()
		timer := time.NewTimer(time.Duration(sec) * time.Second)
		select {
		case <-stop:
			timer.Stop()
			arStore.appendLog(AutoReserveLogEntry{Level: "info", Message: "监控已停止"})
			return
		case <-timer.C:
		}
		if !arStore.getConfig().Enabled {
			m.mu.Lock()
			if m.running {
				m.running = false
			}
			m.mu.Unlock()
			arStore.appendLog(AutoReserveLogEntry{Level: "info", Message: "监控已停止（配置关闭）"})
			return
		}
	}
}

func (m *autoReserveMonitor) runOnce() {
	m.mu.Lock()
	m.lastTick = time.Now().Format("2006-01-02 15:04:05")
	m.tickCount++
	m.mu.Unlock()

	cfg := arStore.getConfig()
	miss := arMissingConfig(cfg, false)
	if len(miss) > 0 {
		msg := "缺关键配置，跳过本轮：" + strings.Join(miss, "、")
		m.mu.Lock()
		m.lastError = msg
		m.mu.Unlock()
		arStore.appendLog(AutoReserveLogEntry{Level: "fail", Message: msg, DryRun: cfg.DryRun})
		return
	}

	rows, err := arSearchAllRows(cfg)
	if err != nil {
		m.mu.Lock()
		m.lastError = err.Error()
		m.mu.Unlock()
		arStore.appendLog(AutoReserveLogEntry{Level: "fail", Message: "搜索失败：" + err.Error(), DryRun: cfg.DryRun})
		return
	}
	// 每一轮扫描都刷新活动列表（只用于展示）
	arRefreshActivityList(cfg, rows)
	m.mu.Lock()
	m.lastError = ""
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
		// 搜索层粗筛：不在报名期或已参加则跳过
		if n, ok := arAnyInt(dto["timeInRegistrationRange"]); ok && n == 0 {
			continue
		}
		if n, ok := arAnyInt(dto["userJoin"]); ok && n != 0 {
			continue
		}
		if arStore.shouldSkip(activityID, cfg.DryRun) {
			continue
		}
		arStore.appendLog(AutoReserveLogEntry{
			Level:        "info",
			ActivityID:   activityID,
			ActivityName: activityName,
			OrgID:        orgID,
			OrgName:      orgName,
			Message:      "发现可关注活动，拉取详情并尝试预约",
			DryRun:       cfg.DryRun,
		})
		arTryReserve(cfg, activityID, activityName, orgID, orgName)
	}
	// 本轮没有新的可预约活动时不记日志，避免无效日志刷屏
}

func arSearchRows(cfg AutoReserveConfig) ([]map[string]any, error) {
	it, rec, err := findTemplateByPath("poi/getSimplePage")
	if err != nil {
		return nil, err
	}
	_ = it
	bodyMap := map[string]any{}
	if rec.Body != nil && *rec.Body != "" {
		_ = json.Unmarshal([]byte(*rec.Body), &bodyMap)
	}
	bodyMap["keywords"] = ""
	bodyMap["activityStatus"] = []any{}
	bodyMap["activityRegisterStatus"] = []any{}
	bodyMap["activityAge"] = []any{}
	bodyMap["activityType"] = []any{}
	bodyMap["activityTheme"] = []any{}
	bodyMap["activityCycles"] = []any{}
	delete(bodyMap, "startTime")
	delete(bodyMap, "endTime")
	bodyMap["availableOnly"] = false
	bodyMap["pageIndex"] = 1
	bodyMap["pageSize"] = 50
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
	status, text, sendErr := arProxySaved(rec, "POST", rec.URL, &body, 20*time.Second)
	if sendErr != nil {
		return nil, sendErr
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("搜索 HTTP %d", status)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, fmt.Errorf("搜索响应不是 JSON")
	}
	data := arMap(parsed["data"])
	rowsAny := arList(nil)
	if data != nil {
		rowsAny = arList(data["rows"])
	}
	out := []map[string]any{}
	for _, item := range rowsAny {
		if m := arMap(item); m != nil {
			out = append(out, m)
		}
	}
	return out, nil
}

func arFetchDetail(activityID string) (map[string]any, error) {
	return arFetchDetailAs(activityID, "")
}

// 可在测试中替换，用来模拟慢详情请求。
var arFetchDetailAsFn = arFetchDetailAs

// arFetchDetailAs 用指定登录身份拉活动详情；account 为空时用当前选中的登录身份。
func arFetchDetailAs(activityID, account string) (map[string]any, error) {
	it, rec, err := findTemplateByPath("getActivityRegistrationDetail")
	if err != nil {
		return nil, err
	}
	_ = it
	u, err := url.Parse(rec.URL)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("activityId", activityID)
	u.RawQuery = q.Encode()
	status, text, sendErr := proxySavedAs(rec, "GET", u.String(), nil, 20*time.Second, account)
	if sendErr != nil {
		return nil, sendErr
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("详情 HTTP %d", status)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, fmt.Errorf("详情响应不是 JSON")
	}
	data := arMap(parsed["data"])
	if data == nil {
		return nil, fmt.Errorf("详情无 data：%s", arAnyStr(arMap(parsed["status"])["desc"]))
	}
	return data, nil
}

func arFetchBabies(activityID, suitableAge string) ([]any, error) {
	return arFetchBabiesAs(activityID, suitableAge, "")
}

func arFetchBabiesAs(activityID, suitableAge, account string) ([]any, error) {
	it, rec, err := findTemplatePreferID(30, "parent/getStatus")
	if err != nil {
		it, rec, err = findTemplateByPath("ai-xiaobao-service/api/xiaobao/")
	}
	if err != nil {
		return nil, err
	}
	_ = it
	base, err := url.Parse(rec.URL)
	if err != nil || base.Host == "" {
		return nil, fmt.Errorf("宝宝列表模板地址无效")
	}
	q := url.Values{}
	q.Set("activityId", activityID)
	q.Set("suitableAge", suitableAge)
	target := base.Scheme + "://" + base.Host + "/ai-xiaobao-service/api/xiaobao/parent/listBabiesWithSuitableAge?" + q.Encode()
	status, text, sendErr := arProxySavedAs(rec, "GET", target, nil, 20*time.Second, account)
	if sendErr != nil {
		return nil, sendErr
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("宝宝列表 HTTP %d", status)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, err
	}
	return arList(parsed["data"]), nil
}

// arUploadAndOCRSignature 返回 signatureUrl 和 OCR 返回的 ocrResult。演练时不上传、不识别。
func arUploadAndOCRSignature(contactName string, dryRun bool) (string, any, error) {
	if dryRun {
		return "https://dry-run.local/auto-reserve-signature.png", "", nil
	}
	pngDataURL, err := arReadSignaturePNGBase64()
	if err != nil {
		return "", nil, err
	}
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

func arDoSignatureUpload(pngDataURL string) (string, error) {
	return arDoSignatureUploadAs(pngDataURL, "")
}

func arDoSignatureUploadAs(pngDataURL, account string) (string, error) {
	// 构造一个假的 http 请求太重；直接复制 handleSignatureUpload 的核心太长。
	// 这里调用已有的上传实现：把 png 交给与 signature.go 相同的路径。
	return arSignatureUploadDataURLAs(pngDataURL, account)
}

func arDoSignatureOCR(contactName, signatureURL string) (bool, any, error) {
	return arDoSignatureOCRAs(contactName, signatureURL, "")
}

func arDoSignatureOCRAs(contactName, signatureURL, account string) (bool, any, error) {
	it, rec, err := signatureTemplate()
	if err != nil {
		return false, nil, err
	}
	_ = it
	base, err := signatureBase(rec)
	if err != nil {
		return false, nil, err
	}
	b, _ := json.Marshal(map[string]any{"contactName": contactName, "signatureUrl": signatureURL})
	body := string(b)
	status, text, sendErr := arProxySavedAs(rec, "POST", base+"/ai-xiaobao-service/api/xiaobao/activity/register/ocr/result", &body, 30*time.Second, account)
	if sendErr != nil {
		return false, nil, sendErr
	}
	if status < 200 || status >= 300 {
		return false, nil, fmt.Errorf("OCR HTTP %d", status)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return false, nil, err
	}
	data := arMap(parsed["data"])
	if data == nil {
		return false, nil, fmt.Errorf("OCR 无 data")
	}
	if v, ok := data["sameResult"].(bool); ok {
		return v, data["ocrResult"], nil
	}
	n, ok := arAnyInt(data["sameResult"])
	return ok && n != 0, data["ocrResult"], nil
}

func arTryReserve(cfg AutoReserveConfig, activityID, activityName, orgID, orgName string) {
	detail, err := arFetchDetail(activityID)
	if err != nil {
		arStore.appendLog(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Message: "拉详情失败：" + err.Error(), DryRun: cfg.DryRun})
		return
	}
	mode := arRegisterModeOf(detail)
	if !mode.CanSubmit {
		// 只有确定以后也不该再报的原因才记已处理；「未到报名时间」等临时原因下一轮还要再看。
		permanent := arPermanentSkip(mode.Reason)
		msg := "不可预约：" + mode.Reason
		if permanent {
			msg += "（以后不再尝试）"
		} else {
			msg += "（暂时不可约，下一轮再看）"
		}
		arStore.appendLog(AutoReserveLogEntry{Level: "skip", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Waiting: mode.Waiting, Message: msg, DryRun: cfg.DryRun})
		if permanent {
			arStore.markDone(activityID, "closed")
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
	miss := arMissingConfig(cfg, needSign)
	if len(miss) > 0 {
		arStore.appendLog(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Waiting: mode.Waiting, Message: "缺配置：" + strings.Join(miss, "、"), DryRun: cfg.DryRun})
		return
	}

	babyIDs := []any{}
	if arNeedsBaby(detail) {
		babies, err := arFetchBabies(arAnyStr(detail["id"]), arAnyStr(detail["suitableAge"]))
		if err != nil {
			arStore.appendLog(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Message: "宝宝列表失败：" + err.Error(), DryRun: cfg.DryRun})
			return
		}
		id, reason := arFirstSelectableBabyID(babies)
		if id == nil {
			arStore.appendLog(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Message: reason, DryRun: cfg.DryRun})
			return
		}
		babyIDs = []any{id}
	}

	sigURL := ""
	var ocrResult any
	if needSign {
		u, ocr, err := arUploadAndOCRSignature(cfg.ContactName, cfg.DryRun)
		if err != nil {
			arStore.appendLog(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Message: "签字失败：" + err.Error(), DryRun: cfg.DryRun})
			return
		}
		sigURL = u
		ocrResult = ocr
	}
	atts, err := arBuildAttachmentList(files, sigURL, ocrResult)
	if err != nil {
		arStore.appendLog(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Message: err.Error(), DryRun: cfg.DryRun})
		return
	}

	payload := map[string]any{
		"activityId":         detail["id"],
		"babyIdList":         babyIDs,
		"contactName":        cfg.ContactName,
		"contactPhone":       cfg.ContactPhone,
		"parentIdentityList": cfg.ParentIdentityList,
		"district":           cfg.District,
		"provId":             cfg.ProvID,
		"cityId":             cfg.CityID,
		"areaId":             cfg.AreaID,
		"streetId":           cfg.StreetID,
		"address":            cfg.Address,
		"waitingFlag":        mode.Waiting,
		"attachmentList":     atts,
	}

	summary := arPayloadSummary(payload)
	if cfg.DryRun {
		arStore.appendLog(AutoReserveLogEntry{
			Level: "success", ActivityID: activityID, ActivityName: activityName,
			OrgID: orgID, OrgName: orgName, Waiting: mode.Waiting, DryRun: true,
			Message:        "演练成功：已组装报名请求，未真实提交（dryRun）",
			PayloadSummary: summary,
		})
		// 只记入演练记录，不写 done，之后切到正式模式仍会正式提交。
		arStore.markDrySeen(activityID)
		return
	}

	// 正式提交：走与 handleActivityRegister 相同的模板与 confirmWrite
	it, rec, err := findTemplateByPath("activity/register")
	if err != nil {
		arStore.appendLog(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, Message: err.Error(), DryRun: false})
		return
	}
	_ = it
	bodyBytes, _ := json.Marshal(payload)
	body := string(bodyBytes)
	status, text, sendErr := arProxySaved(rec, "POST", rec.URL, &body, 20*time.Second)
	if sendErr != nil {
		arStore.appendLog(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Waiting: mode.Waiting, Message: "报名请求失败：" + sendErr.Error(), PayloadSummary: summary})
		return
	}
	var parsed map[string]any
	_ = json.Unmarshal([]byte(text), &parsed)
	code := arAnyStr(arMap(parsed["status"])["code"])
	desc := arAnyStr(arMap(parsed["status"])["desc"])
	if status >= 200 && status < 300 && (code == "200" || code == "") {
		arStore.appendLog(AutoReserveLogEntry{Level: "success", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Waiting: mode.Waiting, Message: "报名成功：" + desc, PayloadSummary: summary})
		arStore.markDone(activityID, "registered")
		return
	}
	arStore.appendLog(AutoReserveLogEntry{Level: "fail", ActivityID: activityID, ActivityName: activityName, OrgID: orgID, OrgName: orgName, Waiting: mode.Waiting, Message: fmt.Sprintf("报名失败 HTTP %d code=%s desc=%s", status, code, desc), PayloadSummary: summary})
}
