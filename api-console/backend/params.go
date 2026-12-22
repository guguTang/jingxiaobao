package main

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

const cacheNote = "前端生成的随机小数，用来避免缓存，不是业务参数（可选）"

type endpointMeta struct {
	Title  string
	Writes bool
}

type semanticInfo struct {
	Label    string
	Meaning  string
	Inferred bool
}

type ParamDef struct {
	Key       string      `json:"key"`
	Name      string      `json:"name"`
	Location  string      `json:"location"`
	Type      string      `json:"type"`
	Example   interface{} `json:"example"`
	Label     string      `json:"label"`
	Meaning   string      `json:"meaning"`
	Inferred  bool        `json:"inferred"`
	Cache     bool        `json:"cache"`
	Sensitive bool        `json:"sensitive"`
}

var endpointList = []struct {
	Frag string
	Meta endpointMeta
}{
	{"getActivityRegistrationDetail", endpointMeta{"活动报名详情", false}},
	{"mini-program-configs", endpointMeta{"小程序配置（跳转的第三方小程序）", false}},
	{"front/ops/slot", endpointMeta{"运营位内容", false}},
	{"getDailyQuote", endpointMeta{"每日金句", false}},
	{"xlog.3ren.cn", endpointMeta{"埋点上报", false}},
	{"poi/getSimplePage", endpointMeta{"地图活动/机构分页列表", false}},
	{"personal-sign/front/records", endpointMeta{"个人签到记录", false}},
	{"common/treeRegion", endpointMeta{"地区树", false}},
	{"listIdentityType", endpointMeta{"家长与宝宝身份类型列表", false}},
	{"parent/last/registration/info", endpointMeta{"上次报名信息", false}},
	{"credit-score/eligibility", endpointMeta{"信用分报名资格", false}},
	{"representation/unread-summary", endpointMeta{"社区代言未读汇总", false}},
	{"activity/register", endpointMeta{"报名活动（会新增报名）", true}},
	{"generateCheckinQrCode", endpointMeta{"生成活动签到二维码", false}},
	{"getRegistrationDetail", endpointMeta{"报名详情", false}},
	{"getMyActivities", endpointMeta{"我的活动列表", false}},
	{"cancelRegistration", endpointMeta{"取消报名（会取消报名）", true}},
}

type semKey struct{ Frag, Loc, Name string }

var semantics = map[semKey]semanticInfo{
	{"getActivityRegistrationDetail", "query", "activityId"}: {"活动 ID", "要查看报名详情的活动编号。#1 抓到 44943，#16 抓到 26715「冬藏养正气，护好小脾胃」", false},
	{"front/ops/slot", "query", "targetCode"}:                 {"运营目标编码", "运营位所属的产品/端，样例 JXB，响应里对应 targetName「京小宝」", false},
	{"front/ops/slot", "query", "slotCode"}:                   {"运营位编码", "要取哪个运营位的内容：HOME 为首页，JDRECOMMEND 为京东好物推荐", false},
	{"getDailyQuote", "query", "currentTime"}:                 {"当前时间", "客户端当前时间的毫秒时间戳，服务端按它判断时段并返回对应金句（响应 timePeriod 为 afternoon）", true},
	{"common/treeRegion", "query", "streetFlag"}:              {"是否包含街道", "0 只返回省/市/区三级；1 额外返回街道一级（响应里多一层 districts）", false},
	{"generateCheckinQrCode", "query", "activityId"}:          {"活动 ID", "要生成签到二维码的活动编号，样例 26715", false},
	{"getRegistrationDetail", "query", "registrationId"}:      {"报名记录 ID", "报名成功后返回的报名编号，样例 753106，用来查看这条报名的详情", false},
	{"poi/getSimplePage", "body", "activityType"}:             {"活动类型筛选", "活动类型编码列表，空数组表示不限", true},
	{"poi/getSimplePage", "body", "activityStatus"}:           {"活动状态筛选", "活动状态编码列表，空数组表示不限", true},
	{"poi/getSimplePage", "body", "activityRegisterStatus"}:   {"报名状态筛选", "报名状态编码列表，#12 传了 [\"1\"]，空数组表示不限", true},
	{"poi/getSimplePage", "body", "activityAge"}:              {"适龄筛选", "适龄段编码列表，样例 [\"2\"]", true},
	{"poi/getSimplePage", "body", "activitySort"}:             {"排序方式", "列表排序编码，样例 \"2\"；#7 没有这个字段", true},
	{"poi/getSimplePage", "body", "activityTheme"}:            {"活动主题筛选", "活动主题编码列表，空数组表示不限", true},
	{"poi/getSimplePage", "body", "activityArea"}:             {"活动区域筛选", "区域编码列表，空数组表示不限", true},
	{"poi/getSimplePage", "body", "activityCycles"}:           {"活动周期筛选", "按周划分的日期区间列表，例如 20261228—20270103", true},
	{"poi/getSimplePage", "body", "pcode"}:                    {"省级编码", "省行政区划编码，样例 110000 北京市", false},
	{"poi/getSimplePage", "body", "citycode"}:                 {"市级编码", "市行政区划编码，样例 110100", false},
	{"poi/getSimplePage", "body", "adcode"}:                   {"区县编码", "区县行政区划编码，样例 110108 海淀区", false},
	{"poi/getSimplePage", "body", "latitude"}:                 {"地图中心纬度", "当前地图中心点纬度，用来按位置查找附近活动", true},
	{"poi/getSimplePage", "body", "longitude"}:                {"地图中心经度", "当前地图中心点经度，用来按位置查找附近活动", true},
	{"poi/getSimplePage", "body", "keywords"}:                 {"搜索关键词", "按名称搜索活动或机构，空字符串表示不搜索", false},
	{"poi/getSimplePage", "body", "availableOnly"}:            {"只看可报名", "true 时只返回当前可报名的活动；#11、#12 为 true", true},
	{"poi/getSimplePage", "body", "dataType"}:                 {"数据类型", "查询的数据类型编码，样例 6，具体含义不确定", true},
	{"poi/getSimplePage", "body", "distance"}:                 {"搜索半径", "以中心点为圆心的搜索距离，单位推测为米，样例 5000", true},
	{"poi/getSimplePage", "body", "isMove"}:                   {"是否移动地图", "标记是否由拖动地图触发，样例 1", true},
	{"poi/getSimplePage", "body", "personLatitude"}:           {"用户位置纬度", "用户当前定位的纬度，用来计算距离", true},
	{"poi/getSimplePage", "body", "personLongitude"}:          {"用户位置经度", "用户当前定位的经度，用来计算距离", true},
	{"poi/getSimplePage", "body", "pageIndex"}:                {"页码", "分页页码，从 1 开始", false},
	{"poi/getSimplePage", "body", "pageSize"}:                 {"每页条数", "每页返回的条数，样例 50", false},
	{"activity/register", "body", "contactName"}:              {"联系人姓名", "报名联系人姓名", false},
	{"activity/register", "body", "contactPhone"}:             {"联系人电话", "报名联系人手机号", false},
	{"activity/register", "body", "parentIdentityList"}:       {"家长身份", "报名家长与宝宝的身份编码列表，样例 [\"baba\"] 即爸爸，取值来自 listIdentityType", false},
	{"activity/register", "body", "district"}:                 {"所在地区文字", "省 市 区 街道的名称拼接，样例「北京市 市直属 海淀区 西三旗街道」", false},
	{"activity/register", "body", "address"}:                  {"详细地址", "报名填写的详细地址", false},
	{"activity/register", "body", "provId"}:                   {"省 ID", "省级地区编号，样例 110000", false},
	{"activity/register", "body", "cityId"}:                   {"市 ID", "市级地区编号，样例 110100", false},
	{"activity/register", "body", "areaId"}:                   {"区 ID", "区县地区编号，样例 110108 海淀区", false},
	{"activity/register", "body", "streetId"}:                 {"街道 ID", "街道编号，样例 1101080016 西三旗街道", false},
	{"activity/register", "body", "activityId"}:               {"活动 ID", "要报名的活动编号，样例 \"26715\"（字符串）", false},
	{"activity/register", "body", "waitingFlag"}:              {"是否候补", "true 表示报名候补，false 表示正常报名，样例 false", true},
	{"activity/register", "body", "babyIdList"}:               {"宝宝 ID 列表", "参与活动的宝宝编号列表，样例为空数组", true},
	{"activity/register", "body", "attachmentList"}:           {"附件列表", "报名上传的附件列表，样例为空数组", true},
	{"cancelRegistration", "body", "registrationId"}:          {"报名记录 ID", "要取消的报名编号，样例 753106", false},
	{"xlog.3ren.cn", "body", "api_key"}:                       {"埋点项目密钥", "埋点上报用的项目 key，页面上隐藏", false},
	{"xlog.3ren.cn", "body", "batch"}:                         {"事件批次", "一次上报的埋点事件数组，含事件名、页面路径、设备信息等", false},
}

var sensitiveParams = map[string]bool{"contactPhone": true, "address": true, "api_key": true}

func endpointInfo(u string) endpointMeta {
	for _, e := range endpointList {
		if strings.Contains(u, e.Frag) {
			return e.Meta
		}
	}
	return endpointMeta{}
}

func lookupSem(u, loc, name string) (semanticInfo, bool) {
	for k, v := range semantics {
		if k.Loc == loc && k.Name == name && strings.Contains(u, k.Frag) {
			return v, true
		}
	}
	return semanticInfo{}, false
}

func valueType(v interface{}) string {
	switch t := v.(type) {
	case bool:
		return "boolean"
	case float64:
		if t == float64(int64(t)) {
			return "integer"
		}
		return "number"
	case json.Number:
		s := t.String()
		if strings.ContainsAny(s, ".eE") {
			return "number"
		}
		return "integer"
	case []interface{}:
		return "array"
	case map[string]interface{}:
		return "object"
	case nil:
		return "null"
	default:
		return "string"
	}
}

func queryType(text string) string {
	l := strings.ToLower(text)
	if l == "true" || l == "false" {
		return "boolean"
	}
	if _, err := strconv.ParseInt(text, 10, 64); err == nil {
		return "integer"
	}
	if _, err := strconv.ParseFloat(text, 64); err == nil {
		return "number"
	}
	return "string"
}

func splitQuery(raw string) [][2]string {
	var out [][2]string
	if raw == "" {
		return out
	}
	for _, part := range strings.Split(raw, "&") {
		if part == "" {
			continue
		}
		kv := strings.SplitN(part, "=", 2)
		k, _ := url.QueryUnescape(kv[0])
		v := ""
		if len(kv) == 2 {
			v, _ = url.QueryUnescape(kv[1])
		}
		out = append(out, [2]string{k, v})
	}
	return out
}

func jsonObjectKeyOrder(raw string) []string {
	dec := json.NewDecoder(strings.NewReader(raw))
	t, err := dec.Token()
	if err != nil || t != json.Delim('{') {
		return nil
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		key, ok := tok.(string)
		if !ok {
			break
		}
		keys = append(keys, key)
		var skip interface{}
		if err := dec.Decode(&skip); err != nil {
			break
		}
	}
	return keys
}

func describeParams(rec *Record) []ParamDef {
	u := rec.URL
	var out []ParamDef
	parsed, err := url.Parse(u)
	if err == nil {
		for _, pair := range splitQuery(parsed.RawQuery) {
			name, value := pair[0], pair[1]
			label, meaning := name, "语义未识别"
			inferred, cache := true, false
			if name == "v" {
				label, meaning, inferred, cache = "缓存随机数", cacheNote, false, true
			} else if info, ok := lookupSem(u, "query", name); ok {
				label, meaning, inferred = info.Label, info.Meaning, info.Inferred
			}
			out = append(out, ParamDef{
				Key: "query." + name, Name: name, Location: "query", Type: queryType(value),
				Example: value, Label: label, Meaning: meaning, Inferred: inferred, Cache: cache,
				Sensitive: sensitiveParams[name],
			})
		}
	}
	if rec.Body != nil && *rec.Body != "" {
		var data map[string]interface{}
		if err := json.Unmarshal([]byte(*rec.Body), &data); err == nil {
			keys := jsonObjectKeyOrder(*rec.Body)
			if len(keys) == 0 {
				for k := range data {
					keys = append(keys, k)
				}
			}
			for _, name := range keys {
				value, ok := data[name]
				if !ok {
					continue
				}
				label, meaning := name, "语义未识别"
				inferred := true
				if info, ok := lookupSem(u, "body", name); ok {
					label, meaning, inferred = info.Label, info.Meaning, info.Inferred
				}
				out = append(out, ParamDef{
					Key: "body." + name, Name: name, Location: "body", Type: valueType(value),
					Example: value, Label: label, Meaning: meaning, Inferred: inferred,
					Sensitive: sensitiveParams[name],
				})
			}
		}
	}
	return out
}
