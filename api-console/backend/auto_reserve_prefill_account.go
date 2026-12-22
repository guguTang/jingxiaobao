package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// arPrefillFromUserInfo 从指定登录身份的用户信息读取报名配置。
// 不使用已保存的自动预约配置，这样「重置」会覆盖表单里当前填写的值。
// 来源：上次报名 last/registration/info，缺的再从家长信息 parent/get 补。
func arPrefillFromUserInfo(account string) map[string]any {
	out := map[string]any{
		"contactName":        "",
		"parentIdentityList": []string{},
		"contactPhone":       "",
		"address":            "",
		"district":           "",
		"provId":             nil,
		"cityId":             nil,
		"areaId":             nil,
		"streetId":           nil,
		"accountName":        account,
		"sources":            map[string]string{},
	}
	sources := map[string]string{}

	if it, rec, err := findTemplateByPath("last/registration/info"); err == nil {
		_ = it
		status, text, sendErr := proxySavedAs(rec, "GET", rec.URL, nil, 20*time.Second, account)
		if sendErr == nil && status >= 200 && status < 300 {
			var parsed map[string]any
			if json.Unmarshal([]byte(text), &parsed) == nil {
				data := arMap(parsed["data"])
				if data != nil {
					if arAnyStr(data["contactName"]) != "" {
						out["contactName"] = data["contactName"]
						sources["contactName"] = "上次报名"
					}
					if arAnyStr(data["contactPhone"]) != "" {
						out["contactPhone"] = data["contactPhone"]
						sources["contactPhone"] = "上次报名"
					}
					if arAnyStr(data["address"]) != "" {
						out["address"] = data["address"]
						sources["address"] = "上次报名"
					}
					if arAnyStr(data["district"]) != "" {
						out["district"] = data["district"]
						sources["district"] = "上次报名"
					}
					for _, k := range []string{"provId", "cityId", "areaId", "streetId"} {
						if data[k] != nil && arAnyStr(data[k]) != "" {
							out[k] = data[k]
							sources[k] = "上次报名"
						}
					}
					ids := []string{}
					for _, item := range arList(data["parentIdentityList"]) {
						if m := arMap(item); m != nil {
							if c := arAnyStr(m["code"]); c != "" {
								ids = append(ids, c)
							}
						} else if s := arAnyStr(item); s != "" {
							ids = append(ids, s)
						}
					}
					if len(ids) > 0 {
						out["parentIdentityList"] = ids
						sources["parentIdentityList"] = "上次报名"
					}
				}
			}
		}
	}

	if it, rec, err := findTemplatePreferID(29, "parent/get?"); err == nil {
		_ = it
		status, text, sendErr := proxySavedAs(rec, "GET", rec.URL, nil, 20*time.Second, account)
		if sendErr == nil && status >= 200 && status < 300 {
			var parsed map[string]any
			if json.Unmarshal([]byte(text), &parsed) == nil {
				data := arMap(parsed["data"])
				if data != nil {
					if arAnyStr(out["contactPhone"]) == "" && arAnyStr(data["contactPhone"]) != "" {
						out["contactPhone"] = data["contactPhone"]
						sources["contactPhone"] = "家长信息"
					}
					if arAnyStr(out["address"]) == "" && arAnyStr(data["address"]) != "" {
						out["address"] = data["address"]
						sources["address"] = "家长信息"
					}
					if len(arStringList(out["parentIdentityList"])) == 0 {
						code := arAnyStr(data["identity"])
						if code != "" {
							out["parentIdentityList"] = []string{code}
							sources["parentIdentityList"] = "家长信息 identity"
						}
					}
					if arAnyStr(out["district"]) == "" {
						parts := []string{}
						for _, k := range []string{"provName", "cityName", "areaName", "streetName"} {
							if s := arAnyStr(data[k]); s != "" {
								parts = append(parts, s)
							}
						}
						if len(parts) > 0 {
							out["district"] = strings.Join(parts, " ")
							sources["district"] = "家长信息"
						}
					}
					for _, k := range []string{"provId", "cityId", "areaId", "streetId"} {
						if (out[k] == nil || arAnyStr(out[k]) == "") && data[k] != nil && arAnyStr(data[k]) != "" {
							out[k] = data[k]
							sources[k] = "家长信息"
						}
					}
					if arAnyStr(out["contactName"]) == "" {
						for _, k := range []string{"contactName", "parentName", "name", "realName"} {
							if s := arAnyStr(data[k]); s != "" {
								out["contactName"] = s
								sources["contactName"] = "家长信息"
								break
							}
						}
					}
				}
			}
		}
	}

	out["sources"] = sources
	out["contactPhoneMasked"] = arMaskPhone(arAnyStr(out["contactPhone"]))
	out["addressMasked"] = arMaskAddress(arAnyStr(out["address"]))
	return out
}

func arStringList(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := []string{}
		for _, item := range x {
			if s := arAnyStr(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// GET /api/auto-reserve/account-prefill?account=登录身份
// 按抽屉里当前选择的账号读取用户信息，不看全局当前登录身份。
func handleAutoReserveAccountPrefill(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	account := strings.TrimSpace(r.URL.Query().Get("account"))
	if account == "" {
		writeJSON(w, 400, map[string]any{"error": "请选择登录身份"})
		return
	}
	if _, err := loadAuthProfileByName(account); err != nil {
		writeJSON(w, 404, map[string]any{"error": "登录身份不存在"})
		return
	}
	writeJSON(w, 200, arPrefillFromUserInfo(account))
}
