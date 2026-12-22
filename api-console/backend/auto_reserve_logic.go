package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// 自动预约：报名判断与请求组装。
// 候补/报名判断与 ActivityDetailPanels.registerModeOf 一致。
// 园所过滤用搜索结果的 orgId；区域用 pcode/citycode/adcode。

var parentActivityTypes = map[string]bool{
	"parent_classroom": true,
	"parent_salon":     true,
}

type arRegisterMode struct {
	Waiting   bool
	CanSubmit bool
	Label     string
	Reason    string
}

func arAnyStr(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return t.String()
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprintf("%v", v)
	}
}

func arAnyInt(v any) (int64, bool) {
	s := strings.TrimSpace(arAnyStr(v))
	if s == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		f, err2 := strconv.ParseFloat(s, 64)
		if err2 != nil {
			return 0, false
		}
		return int64(f), true
	}
	return n, true
}

func arMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func arList(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	return nil
}

// registerModeOf：对照前端 ActivityDetailPanels.registerModeOf
func arRegisterModeOf(d map[string]any) arRegisterMode {
	if d == nil {
		return arRegisterMode{}
	}
	now := time.Now().UnixMilli()
	status, _ := arAnyInt(d["activityStatus"])
	urs, _ := arAnyInt(d["userRegistrationStatus"])
	count, countOK := arAnyInt(d["registrationCount"])
	max, maxOK := arAnyInt(d["maxTotalFamilies"])
	full := countOK && maxOK && d["maxTotalFamilies"] != nil && count >= max
	rs, _ := arAnyInt(d["registrationStartTime"])
	re, _ := arAnyInt(d["registrationEndTime"])
	inRange := rs > 0 && re > 0 && now >= rs && now <= re

	if urs == 1 || urs == 2 {
		label := "已报名"
		if urs == 2 {
			label = "候补中"
		}
		return arRegisterMode{Waiting: full, CanSubmit: false, Label: label, Reason: label}
	}
	if b, ok := d["userAddRequestFlag"].(bool); ok && b {
		return arRegisterMode{Waiting: full, CanSubmit: false, Label: "已请求加场", Reason: "已请求加场"}
	}
	if status == 0 {
		if inRange {
			if full {
				return arRegisterMode{Waiting: true, CanSubmit: true, Label: "名额已满，候补", Reason: "报名人数已达上限，本次提交为候补"}
			}
			return arRegisterMode{Waiting: false, CanSubmit: true, Label: "立即预约报名", Reason: "名额未满，本次提交为报名"}
		}
		if re > 0 && now > re {
			return arRegisterMode{Waiting: full, CanSubmit: false, Label: "求加场", Reason: "报名已结束"}
		}
		return arRegisterMode{Waiting: full, CanSubmit: false, Label: "未到报名时间", Reason: "未到报名时间"}
	}
	reason := "活动已开始"
	if status == 2 {
		reason = "活动已结束"
	}
	return arRegisterMode{Waiting: full, CanSubmit: false, Label: "求加场", Reason: reason}
}

// arPermanentSkip 判断「不可预约」是否确定以后也不该再报。
// 永久：已报名、候补中、已请求加场、报名已结束、活动已开始、活动已结束。
// 临时：「未到报名时间」以及其它未知原因，下一轮还要再看。
func arPermanentSkip(reason string) bool {
	switch reason {
	case "已报名", "候补中", "已请求加场", "报名已结束", "活动已开始", "活动已结束":
		return true
	}
	return false
}

func arNeedsBaby(d map[string]any) bool {
	if d == nil {
		return false
	}
	atype := arAnyStr(d["activityType"])
	if parentActivityTypes[atype] {
		return false
	}
	max, ok := arAnyInt(d["maxBabiesPerFamily"])
	return ok && max > 0
}

func arBabyDisabledReason(b map[string]any) string {
	cert := arAnyStr(b["certificateNumber"])
	certImg := arAnyStr(b["certificateImgUrl"])
	realname := arAnyStr(b["realname"])
	if (cert == "" && certImg == "") || realname == "" {
		return "身份信息未完善"
	}
	if born, ok := b["bornFlag"].(bool); !ok || !born {
		// 兼容 1/0
		n, nok := arAnyInt(b["bornFlag"])
		if !nok || n == 0 {
			return "未出生"
		}
	}
	if suitable, ok := b["suitableFlag"].(bool); ok {
		if !suitable {
			return "不符合适龄要求"
		}
	} else {
		n, nok := arAnyInt(b["suitableFlag"])
		if nok && n == 0 {
			return "不符合适龄要求"
		}
	}
	return ""
}

func arFirstSelectableBabyID(babies []any) (any, string) {
	for _, item := range babies {
		b := arMap(item)
		if b == nil {
			continue
		}
		born := false
		if v, ok := b["bornFlag"].(bool); ok {
			born = v
		} else if n, ok := arAnyInt(b["bornFlag"]); ok {
			born = n != 0
		}
		if !born {
			continue
		}
		if reason := arBabyDisabledReason(b); reason != "" {
			continue
		}
		if id, ok := b["babyId"]; ok && id != nil && arAnyStr(id) != "" {
			return id, ""
		}
	}
	return nil, "没有可选宝宝"
}

func arActivityAttachments(d map[string]any) []map[string]any {
	out := []map[string]any{}
	for _, item := range arList(d["attachmentList"]) {
		if m := arMap(item); m != nil {
			out = append(out, m)
		}
	}
	return out
}

func arAttachmentSignType(f map[string]any) int {
	n, ok := arAnyInt(f["signType"])
	if !ok {
		return 0
	}
	return int(n)
}

// 组装 attachmentList。signType 0/2 自动同意；signType 1 需要已得到的 signatureUrl。
// ocrResult：signType 1 签字时 OCR 接口返回的 ocrResult，与报名弹窗一致写入 attachmentList。
func arBuildAttachmentList(files []map[string]any, signatureURL string, ocrResult any) ([]any, error) {
	out := []any{}
	for _, f := range files {
		id := f["id"]
		st := arAttachmentSignType(f)
		switch st {
		case 0:
			out = append(out, map[string]any{
				"attachmentId": id,
				"signatureUrl": "",
			})
		case 2:
			out = append(out, map[string]any{
				"agreeFlag":    1,
				"attachmentId": id,
				"signatureUrl": "",
			})
		case 1:
			if strings.TrimSpace(signatureURL) == "" {
				name := arAnyStr(f["attachmentName"])
				if name == "" {
					name = arAnyStr(id)
				}
				return nil, fmt.Errorf("免责文件需要签字：%s（请先配置签字图片）", name)
			}
			out = append(out, map[string]any{
				"attachmentId":          id,
				"signatureUrl":          signatureURL,
				"personalSignatureId":   "",
				"watermarkSignatureUrl": "",
				"ocrResult":             arOCRValue(ocrResult),
			})
		default:
			return nil, fmt.Errorf("未知 signType：%d", st)
		}
	}
	return out, nil
}

func arMaskPhone(phone string) string {
	p := strings.TrimSpace(phone)
	if len(p) < 7 {
		if p == "" {
			return ""
		}
		return "****"
	}
	return p[:3] + "****" + p[len(p)-4:]
}

func arMaskAddress(addr string) string {
	a := strings.TrimSpace(addr)
	if a == "" {
		return ""
	}
	if len([]rune(a)) <= 4 {
		return "****"
	}
	r := []rune(a)
	return string(r[:2]) + "****" + string(r[len(r)-2:])
}

func arPayloadSummary(payload map[string]any) map[string]any {
	atts := arList(payload["attachmentList"])
	return map[string]any{
		"activityId":         payload["activityId"],
		"contactName":        payload["contactName"],
		"contactPhone":       arMaskPhone(arAnyStr(payload["contactPhone"])),
		"parentIdentityList": payload["parentIdentityList"],
		"babyIdList":         payload["babyIdList"],
		"waitingFlag":        payload["waitingFlag"],
		"district":           payload["district"],
		"address":            arMaskAddress(arAnyStr(payload["address"])),
		"attachmentCount":    len(atts),
	}
}

// 缺关键配置时返回原因列表；有缺项就不要自动提交。
func arMissingConfig(cfg AutoReserveConfig, needSign bool) []string {
	miss := []string{}
	if strings.TrimSpace(cfg.ContactName) == "" {
		miss = append(miss, "报名的家长姓名")
	}
	if len(cfg.ParentIdentityList) == 0 {
		miss = append(miss, "参加活动的家长")
	}
	if strings.TrimSpace(cfg.ContactPhone) == "" {
		miss = append(miss, "联系电话（可从上次报名或家长信息自动带入）")
	}
	if strings.TrimSpace(cfg.Address) == "" {
		miss = append(miss, "家庭详细住址（可从上次报名自动带入）")
	}
	if strings.TrimSpace(cfg.District) == "" && (cfg.ProvID == nil || arAnyStr(cfg.ProvID) == "") {
		miss = append(miss, "所在地区（可从上次报名自动带入）")
	}
	if len(cfg.Orgs) == 0 && len(cfg.RegionPath) == 0 {
		miss = append(miss, "监控的幼儿园或所在区域（至少指定一类）")
	}
	if needSign && !arStore.hasSignatureFile() {
		miss = append(miss, "签字使用的图片")
	}
	return miss
}

func arReadSignaturePNGBase64() (string, error) {
	p := arStore.signaturePath()
	b, err := os.ReadFile(p)
	if err != nil {
		return "", fmt.Errorf("读取签字图片失败：%w", err)
	}
	if len(b) < 8 || b[0] != 0x89 || b[1] != 'P' || b[2] != 'N' || b[3] != 'G' {
		return "", fmt.Errorf("签字图片不是 PNG")
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b), nil
}

// arOCRValue 与前端 st.ocrResult || '' 一致：没有值时写空字符串，有值时原样带上。
func arOCRValue(v any) any {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return v
}
