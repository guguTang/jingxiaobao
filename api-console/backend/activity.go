package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 活动模块：复用已保存请求的登录头和样例 body，按路径匹配模板，不硬编码编号。

type activityTemplate struct {
	ID     int    `json:"id"`
	Method string `json:"method"`
	URL    string `json:"url"`
	Title  string `json:"title"`
}

func findTemplateByPath(frags ...string) (*IndexItem, *Record, error) {
	idx, err := loadIndex()
	if err != nil {
		return nil, nil, err
	}
	var best *IndexItem
	bestScore := -1
	for i := range idx.Requests {
		it := &idx.Requests[i]
		path := strings.ToLower(it.URL)
		score := -1
		for _, f := range frags {
			if strings.Contains(path, strings.ToLower(f)) {
				score = 1
				if it.Title != "" {
					score = 2
				}
				// 搜索优先带 keywords 样例 / 标题含「搜索」
				if strings.Contains(it.Title, "搜索") {
					score = 3
				}
				break
			}
		}
		if score > bestScore {
			bestScore = score
			best = it
		}
	}
	if best == nil || bestScore < 0 {
		return nil, nil, fmt.Errorf("没有找到匹配的已保存接口")
	}
	rec, err := loadRecord(best)
	if err != nil {
		return nil, nil, err
	}
	return best, rec, nil
}

func templateInfo(it *IndexItem) activityTemplate {
	title := savedTitle(*it)
	return activityTemplate{ID: it.ID, Method: it.Method, URL: it.URL, Title: title}
}

func handleActivityMeta(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	out := map[string]any{}
	type need struct {
		Key   string
		Frags []string
	}
	for _, n := range []need{
		{"search", []string{"poi/getSimplePage"}},
		{"detail", []string{"getActivityRegistrationDetail"}},
		{"mine", []string{"getMyActivities"}},
		{"regions", []string{"common/treeRegion"}},
		{"register", []string{"activity/register"}},
		{"cancel", []string{"cancelRegistration"}},
		{"identities", []string{"listIdentityType"}},
		{"lastRegistration", []string{"last/registration/info"}},
		{"registrationDetail", []string{"getRegistrationDetail"}},
		{"achievement", []string{"achievement/front/detail"}},
	} {
		it, _, err := findTemplateByPath(n.Frags...)
		if err != nil {
			out[n.Key] = nil
			continue
		}
		out[n.Key] = templateInfo(it)
	}
	writeJSON(w, 200, map[string]any{"templates": out})
}

func proxySaved(rec *Record, method, rawURL string, body *string, timeout time.Duration) (int, string, error) {
	return proxySavedAs(rec, method, rawURL, body, timeout, "")
}

func proxySavedAs(rec *Record, method, rawURL string, body *string, timeout time.Duration, accountName string) (int, string, error) {
	if method == "" {
		method = rec.Method
	}
	headers := buildHeaders(rec, false)
	if strings.TrimSpace(accountName) != "" {
		applyNamedAuthProfileToHeaders(headers, accountName)
	} else {
		applyAuthProfileToHeaders(headers)
	}
	return sendRequest(method, rawURL, headers, body, timeout)
}

type activitySearchReq struct {
	Keywords               string   `json:"keywords"`
	Pcode                  *int     `json:"pcode"`
	Citycode               *int     `json:"citycode"`
	Adcode                 *int     `json:"adcode"`
	ActivityStatus         []string `json:"activityStatus"`
	ActivityRegisterStatus []string `json:"activityRegisterStatus"`
	ActivityAge            []string `json:"activityAge"`
	ActivityType           []any    `json:"activityType"`
	ActivityTheme          []any    `json:"activityTheme"`
	ActivityCycles         []string `json:"activityCycles"`
	// 自定义时间：接口实际接受毫秒时间戳（日期字符串也可以，但结束日期按当天 0 点算）
	StartTime *int64 `json:"startTime"`
	EndTime   *int64 `json:"endTime"`
	AvailableOnly          *bool    `json:"availableOnly"`
	PageIndex              int      `json:"pageIndex"`
	PageSize               int      `json:"pageSize"`
	Latitude               *float64 `json:"latitude"`
	Longitude              *float64 `json:"longitude"`
}

func handleActivitySearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1_000_000))
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": "读取失败"})
		return
	}
	var req activitySearchReq
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSON(w, 400, map[string]any{"error": "参数格式不对"})
			return
		}
	}
	it, rec, err := findTemplateByPath("poi/getSimplePage")
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": err.Error()})
		return
	}
	bodyMap := map[string]any{}
	if rec.Body != nil && *rec.Body != "" {
		_ = json.Unmarshal([]byte(*rec.Body), &bodyMap)
	}
	bodyMap["keywords"] = req.Keywords
	if req.ActivityStatus != nil {
		bodyMap["activityStatus"] = req.ActivityStatus
	} else if _, ok := bodyMap["activityStatus"]; !ok {
		bodyMap["activityStatus"] = []any{}
	}
	if req.ActivityRegisterStatus != nil {
		bodyMap["activityRegisterStatus"] = req.ActivityRegisterStatus
	}
	if req.ActivityAge != nil {
		bodyMap["activityAge"] = req.ActivityAge
	}
	// 类型和主题：请求没传时用空数组，不沿用模板里保存的筛选（#27 模板里保存了「运动健康」）
	if req.ActivityType != nil {
		bodyMap["activityType"] = req.ActivityType
	} else {
		bodyMap["activityType"] = []any{}
	}
	if req.ActivityTheme != nil {
		bodyMap["activityTheme"] = req.ActivityTheme
	} else {
		bodyMap["activityTheme"] = []any{}
	}
	if req.ActivityCycles != nil {
		bodyMap["activityCycles"] = req.ActivityCycles
	}
	// 自定义起止时间。没有选时不带这两个字段，并去掉模板里可能残留的值。
	if req.StartTime != nil {
		bodyMap["startTime"] = *req.StartTime
	} else {
		delete(bodyMap, "startTime")
	}
	if req.EndTime != nil {
		bodyMap["endTime"] = *req.EndTime
	} else {
		delete(bodyMap, "endTime")
	}
	if req.AvailableOnly != nil {
		bodyMap["availableOnly"] = *req.AvailableOnly
	}
	if req.Pcode != nil {
		bodyMap["pcode"] = *req.Pcode
	}
	if req.Citycode != nil {
		bodyMap["citycode"] = *req.Citycode
	}
	if req.Adcode != nil {
		bodyMap["adcode"] = *req.Adcode
	}
	if req.Latitude != nil {
		bodyMap["latitude"] = *req.Latitude
		bodyMap["personLatitude"] = *req.Latitude
	}
	if req.Longitude != nil {
		bodyMap["longitude"] = *req.Longitude
		bodyMap["personLongitude"] = *req.Longitude
	}
	page := req.PageIndex
	if page <= 0 {
		page = 1
	}
	size := req.PageSize
	if size <= 0 {
		size = 50
	}
	bodyMap["pageIndex"] = page
	bodyMap["pageSize"] = size
	if _, ok := bodyMap["dataType"]; !ok {
		bodyMap["dataType"] = 6
	}
	b, err := json.Marshal(bodyMap)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	body := string(b)
	status, text, sendErr := proxySaved(rec, "POST", rec.URL, &body, 20*time.Second)
	if sendErr != nil {
		writeJSON(w, 502, map[string]any{"error": sendErr.Error(), "templateId": it.ID})
		return
	}
	var parsed any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		writeJSON(w, 200, map[string]any{"templateId": it.ID, "httpStatus": status, "raw": text})
		return
	}
	writeJSON(w, 200, map[string]any{"templateId": it.ID, "httpStatus": status, "response": parsed})
}

func handleActivityDetail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	activityID := strings.TrimSpace(r.URL.Query().Get("activityId"))
	if activityID == "" {
		writeJSON(w, 400, map[string]any{"error": "缺少 activityId"})
		return
	}
	it, rec, err := findTemplateByPath("getActivityRegistrationDetail")
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": err.Error()})
		return
	}
	u, err := url.Parse(rec.URL)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": "模板地址无效"})
		return
	}
	q := u.Query()
	q.Set("activityId", activityID)
	u.RawQuery = q.Encode()
	status, text, sendErr := proxySaved(rec, "GET", u.String(), nil, 20*time.Second)
	if sendErr != nil {
		writeJSON(w, 502, map[string]any{"error": sendErr.Error(), "templateId": it.ID})
		return
	}
	var parsed any
	_ = json.Unmarshal([]byte(text), &parsed)
	writeJSON(w, 200, map[string]any{"templateId": it.ID, "httpStatus": status, "response": parsed})
}

// 活动成果：复用已保存的 achievement/front/detail 请求（#33「活动成果」）作模板，只替换 achievementId。只读。
func handleActivityAchievement(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	achievementID := strings.TrimSpace(r.URL.Query().Get("achievementId"))
	if achievementID == "" || achievementID == "0" {
		writeJSON(w, 400, map[string]any{"error": "缺少 achievementId"})
		return
	}
	for _, c := range achievementID {
		if c < '0' || c > '9' {
			writeJSON(w, 400, map[string]any{"error": "achievementId 格式不对"})
			return
		}
	}
	it, rec, err := findTemplateByPath("achievement/front/detail")
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": err.Error()})
		return
	}
	u, err := url.Parse(rec.URL)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": "模板地址无效"})
		return
	}
	q := u.Query()
	q.Set("achievementId", achievementID)
	u.RawQuery = q.Encode()
	status, text, sendErr := proxySaved(rec, "GET", u.String(), nil, 20*time.Second)
	if sendErr != nil {
		writeJSON(w, 502, map[string]any{"error": sendErr.Error(), "templateId": it.ID})
		return
	}
	var parsed any
	_ = json.Unmarshal([]byte(text), &parsed)
	writeJSON(w, 200, map[string]any{"templateId": it.ID, "httpStatus": status, "achievementId": achievementID, "response": parsed})
}

func handleActivitySimpleGet(w http.ResponseWriter, r *http.Request, frags []string, preferStreet bool) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	it, rec, err := findTemplateByPath(frags...)
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": err.Error()})
		return
	}
	rawURL := rec.URL
	if preferStreet {
		u, err := url.Parse(rec.URL)
		if err == nil {
			q := u.Query()
			q.Set("streetFlag", "1")
			u.RawQuery = q.Encode()
			rawURL = u.String()
		}
	}
	status, text, sendErr := proxySaved(rec, rec.Method, rawURL, nil, 20*time.Second)
	if sendErr != nil {
		writeJSON(w, 502, map[string]any{"error": sendErr.Error(), "templateId": it.ID})
		return
	}
	var parsed any
	_ = json.Unmarshal([]byte(text), &parsed)
	writeJSON(w, 200, map[string]any{"templateId": it.ID, "httpStatus": status, "response": parsed})
}

type activityRegisterReq struct {
	ActivityID         any      `json:"activityId"`
	ContactName        string   `json:"contactName"`
	ContactPhone       string   `json:"contactPhone"`
	ParentIdentityList []string `json:"parentIdentityList"`
	District           string   `json:"district"`
	Address            string   `json:"address"`
	ProvID             any      `json:"provId"`
	CityID             any      `json:"cityId"`
	AreaID             any      `json:"areaId"`
	StreetID           any      `json:"streetId"`
	WaitingFlag        bool     `json:"waitingFlag"`
	BabyIdList         []any    `json:"babyIdList"`
	AttachmentList     []any    `json:"attachmentList"`
	ConfirmWrite       bool     `json:"confirmWrite"`
}

func handleActivityRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1_000_000))
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": "读取失败"})
		return
	}
	var req activityRegisterReq
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSON(w, 400, map[string]any{"error": "参数格式不对"})
		return
	}
	if !req.ConfirmWrite {
		writeJSON(w, 409, map[string]any{"error": "报名会修改真实数据，需要确认后才能提交", "needConfirm": true})
		return
	}
	it, rec, err := findTemplateByPath("activity/register")
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": err.Error()})
		return
	}
	// 报名请求体完全按本次表单生成，不再以已保存的 #22 样例 body 为底：
	// 否则表单没传的字段（如 babyIdList）会沿用样例里上一次报名的值。
	bodyMap := map[string]any{
		"babyIdList":     []any{},
		"attachmentList": []any{},
	}
	if req.ActivityID != nil {
		bodyMap["activityId"] = req.ActivityID
	}
	if req.ContactName != "" {
		bodyMap["contactName"] = req.ContactName
	}
	if req.ContactPhone != "" {
		bodyMap["contactPhone"] = req.ContactPhone
	}
	if req.ParentIdentityList != nil {
		bodyMap["parentIdentityList"] = req.ParentIdentityList
	}
	if req.District != "" {
		bodyMap["district"] = req.District
	}
	if req.Address != "" {
		bodyMap["address"] = req.Address
	}
	if req.ProvID != nil {
		bodyMap["provId"] = req.ProvID
	}
	if req.CityID != nil {
		bodyMap["cityId"] = req.CityID
	}
	if req.AreaID != nil {
		bodyMap["areaId"] = req.AreaID
	}
	if req.StreetID != nil {
		bodyMap["streetId"] = req.StreetID
	}
	bodyMap["waitingFlag"] = req.WaitingFlag
	if req.BabyIdList != nil {
		bodyMap["babyIdList"] = req.BabyIdList
	}
	if req.AttachmentList != nil {
		bodyMap["attachmentList"] = req.AttachmentList
	}
	b, _ := json.Marshal(bodyMap)
	body := string(b)
	status, text, sendErr := proxySaved(rec, "POST", rec.URL, &body, 20*time.Second)
	if sendErr != nil {
		writeJSON(w, 502, map[string]any{"error": sendErr.Error(), "templateId": it.ID})
		return
	}
	var parsed any
	_ = json.Unmarshal([]byte(text), &parsed)
	writeJSON(w, 200, map[string]any{"templateId": it.ID, "httpStatus": status, "response": parsed})
}

type activityCancelReq struct {
	RegistrationID any  `json:"registrationId"`
	ConfirmWrite   bool `json:"confirmWrite"`
}

func handleActivityCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 200_000))
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": "读取失败"})
		return
	}
	var req activityCancelReq
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSON(w, 400, map[string]any{"error": "参数格式不对"})
		return
	}
	if !req.ConfirmWrite {
		writeJSON(w, 409, map[string]any{"error": "取消报名会修改真实数据，需要确认后才能提交", "needConfirm": true})
		return
	}
	if req.RegistrationID == nil || fmt.Sprintf("%v", req.RegistrationID) == "" {
		writeJSON(w, 400, map[string]any{"error": "缺少 registrationId"})
		return
	}
	it, rec, err := findTemplateByPath("cancelRegistration")
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": err.Error()})
		return
	}
	bodyMap := map[string]any{"registrationId": req.RegistrationID}
	b, _ := json.Marshal(bodyMap)
	body := string(b)
	status, text, sendErr := proxySaved(rec, "POST", rec.URL, &body, 20*time.Second)
	if sendErr != nil {
		writeJSON(w, 502, map[string]any{"error": sendErr.Error(), "templateId": it.ID})
		return
	}
	var parsed any
	_ = json.Unmarshal([]byte(text), &parsed)
	writeJSON(w, 200, map[string]any{"templateId": it.ID, "httpStatus": status, "response": parsed})
}

// 报名可选宝宝列表：小程序报名页的「选择宝宝」调用
// GET parent/listBabiesWithSuitableAge?suitableAge=..&activityId=..
// 该接口没有单独保存为记录，借用已保存的同服务 GET 请求（优先 #30 parent/getStatus）的请求头，
// 登录头仍按当前选中的登录身份覆盖。只读。
func handleActivityBabies(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	activityID := strings.TrimSpace(r.URL.Query().Get("activityId"))
	if activityID == "" {
		writeJSON(w, 400, map[string]any{"error": "缺少 activityId"})
		return
	}
	it, rec, err := findTemplatePreferID(30, "parent/getStatus")
	if err != nil {
		it, rec, err = findTemplateByPath("ai-xiaobao-service/api/xiaobao/")
	}
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": err.Error()})
		return
	}
	base, err := url.Parse(rec.URL)
	if err != nil || base.Host == "" {
		writeJSON(w, 500, map[string]any{"error": "模板地址无效"})
		return
	}
	q := url.Values{}
	q.Set("activityId", activityID)
	q.Set("suitableAge", strings.TrimSpace(r.URL.Query().Get("suitableAge")))
	target := base.Scheme + "://" + base.Host + "/ai-xiaobao-service/api/xiaobao/parent/listBabiesWithSuitableAge?" + q.Encode()
	status, text, sendErr := proxySaved(rec, "GET", target, nil, 20*time.Second)
	if sendErr != nil {
		writeJSON(w, 502, map[string]any{"error": sendErr.Error(), "templateId": it.ID})
		return
	}
	var parsed any
	_ = json.Unmarshal([]byte(text), &parsed)
	writeJSON(w, 200, map[string]any{"templateId": it.ID, "httpStatus": status, "response": parsed})
}

// 取消候补：复用已保存的「取消候补」接口（POST activity/cancelWaiting），body 与样例一致，只有 registrationId。
func handleActivityCancelWaiting(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 200_000))
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": "读取失败"})
		return
	}
	var req activityCancelReq
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSON(w, 400, map[string]any{"error": "参数格式不对"})
		return
	}
	if !req.ConfirmWrite {
		writeJSON(w, 409, map[string]any{"error": "取消候补会修改真实数据，需要确认后才能提交", "needConfirm": true})
		return
	}
	if req.RegistrationID == nil || fmt.Sprintf("%v", req.RegistrationID) == "" {
		writeJSON(w, 400, map[string]any{"error": "缺少 registrationId"})
		return
	}
	it, rec, err := findTemplateByPath("cancelWaiting")
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": err.Error()})
		return
	}
	b, _ := json.Marshal(map[string]any{"registrationId": req.RegistrationID})
	body := string(b)
	status, text, sendErr := proxySaved(rec, "POST", rec.URL, &body, 20*time.Second)
	if sendErr != nil {
		writeJSON(w, 502, map[string]any{"error": sendErr.Error(), "templateId": it.ID})
		return
	}
	var parsed any
	_ = json.Unmarshal([]byte(text), &parsed)
	writeJSON(w, 200, map[string]any{"templateId": it.ID, "httpStatus": status, "response": parsed})
}

func handleActivity(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/activity")
	path = strings.Trim(path, "/")
	if path == "auth" || strings.HasPrefix(path, "auth/") {
		handleActivityAuth(w, r)
		return
	}
	switch path {
	case "", "meta":
		handleActivityMeta(w, r)
	case "search":
		handleActivitySearch(w, r)
	case "detail":
		handleActivityDetail(w, r)
	case "achievement":
		handleActivityAchievement(w, r)
	case "regions":
		handleActivitySimpleGet(w, r, []string{"common/treeRegion"}, true)
	case "mine":
		handleActivitySimpleGet(w, r, []string{"getMyActivities"}, false)
	case "identities":
		handleActivitySimpleGet(w, r, []string{"listIdentityType"}, false)
	case "lastRegistration":
		handleActivitySimpleGet(w, r, []string{"last/registration/info"}, false)
	case "register":
		handleActivityRegister(w, r)
	case "babies":
		handleActivityBabies(w, r)
	case "cancel":
		handleActivityCancel(w, r)
	case "cancelWaiting":
		handleActivityCancelWaiting(w, r)
	case "signatureRecords":
		handleSignatureRecords(w, r)
	case "signatureOcr":
		handleSignatureOcr(w, r)
	case "signatureUpload":
		handleSignatureUpload(w, r)
	default:
		if strings.HasPrefix(path, "registration/") {
			id := strings.TrimPrefix(path, "registration/")
			if r.Method != http.MethodGet {
				writeJSON(w, 405, map[string]any{"error": "方法不允许"})
				return
			}
			it, rec, err := findTemplateByPath("getRegistrationDetail")
			if err != nil {
				writeJSON(w, 404, map[string]any{"error": err.Error()})
				return
			}
			u, _ := url.Parse(rec.URL)
			q := u.Query()
			q.Set("registrationId", id)
			u.RawQuery = q.Encode()
			status, text, sendErr := proxySaved(rec, "GET", u.String(), nil, 20*time.Second)
			if sendErr != nil {
				writeJSON(w, 502, map[string]any{"error": sendErr.Error(), "templateId": it.ID})
				return
			}
			var parsed any
			_ = json.Unmarshal([]byte(text), &parsed)
			writeJSON(w, 200, map[string]any{"templateId": it.ID, "httpStatus": status, "response": parsed})
			return
		}
		writeJSON(w, 404, map[string]any{"error": "没有这个地址"})
	}
}

