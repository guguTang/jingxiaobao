package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 报名免责文件签字（signType 1），对照小程序：
//   signature 页（activity 模式）：画布导出 png -> fileUpload（先取 material-center/material/v1/token，再 POST 到 TOS）
//     -> signatureUrl = host + key -> POST activity/register/ocr/result {contactName, signatureUrl}，sameResult 为真才算签字成功，带回 ocrResult
//   套用已有个人签名：GET personal-sign/front/records（已保存 #08），取第一条有 signatureUrl 的记录；
//     my-signature 页 apply 模式要求记录的 userName 与报名家长姓名一致。
// 这些接口没有单独保存为记录，借用已保存的同服务请求头（优先 #08），登录头按当前登录身份覆盖。

func signatureTemplate() (*IndexItem, *Record, error) {
	it, rec, err := findTemplatePreferID(8, "personal-sign/front/records")
	if err != nil {
		it, rec, err = findTemplatePreferID(30, "parent/getStatus")
	}
	if err != nil {
		it, rec, err = findTemplateByPath("ai-xiaobao-service/api/xiaobao/")
	}
	return it, rec, err
}

func signatureBase(rec *Record) (string, error) {
	u, err := url.Parse(rec.URL)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("模板地址无效")
	}
	return u.Scheme + "://" + u.Host, nil
}

func writeProxyJSON(w http.ResponseWriter, it *IndexItem, status int, text string, sendErr error, extra map[string]any) {
	if sendErr != nil {
		writeJSON(w, 502, map[string]any{"error": sendErr.Error(), "templateId": it.ID})
		return
	}
	var parsed any
	out := map[string]any{"templateId": it.ID, "httpStatus": status}
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		out["raw"] = text
	} else {
		out["response"] = parsed
	}
	for k, v := range extra {
		out[k] = v
	}
	writeJSON(w, 200, out)
}

func handleSignatureRecords(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	it, rec, err := signatureTemplate()
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": err.Error()})
		return
	}
	base, err := signatureBase(rec)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	status, text, sendErr := proxySaved(rec, "GET", base+"/ai-xiaobao-service/api/xiaobao/personal-sign/front/records", nil, 20*time.Second)
	writeProxyJSON(w, it, status, text, sendErr, nil)
}

type signatureOcrReq struct {
	ContactName  string `json:"contactName"`
	SignatureURL string `json:"signatureUrl"`
}

func handleSignatureOcr(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 100_000))
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": "读取失败"})
		return
	}
	var req signatureOcrReq
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSON(w, 400, map[string]any{"error": "参数格式不对"})
		return
	}
	if strings.TrimSpace(req.ContactName) == "" || strings.TrimSpace(req.SignatureURL) == "" {
		writeJSON(w, 400, map[string]any{"error": "缺少 contactName 或 signatureUrl"})
		return
	}
	it, rec, err := signatureTemplate()
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": err.Error()})
		return
	}
	base, err := signatureBase(rec)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	b, _ := json.Marshal(map[string]any{"contactName": req.ContactName, "signatureUrl": req.SignatureURL})
	body := string(b)
	status, text, sendErr := proxySaved(rec, "POST", base+"/ai-xiaobao-service/api/xiaobao/activity/register/ocr/result", &body, 30*time.Second)
	writeProxyJSON(w, it, status, text, sendErr, nil)
}

func hmacSHA256(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func anyStr(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

// handleSignatureUpload 接收前端画布导出的 png，按小程序 uploader.fileUpload 的方式上传到 TOS，返回 signatureUrl = host + key。
func handleSignatureUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		return
	}
	var png []byte
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeJSON(w, 400, map[string]any{"error": "读取上传内容失败"})
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": "缺少 file"})
			return
		}
		defer f.Close()
		png, _ = io.ReadAll(io.LimitReader(f, 8<<20))
	} else {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 12<<20))
		var req struct {
			PngBase64 string `json:"pngBase64"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSON(w, 400, map[string]any{"error": "参数格式不对"})
			return
		}
		s := req.PngBase64
		if i := strings.Index(s, ","); i >= 0 && strings.HasPrefix(s, "data:") {
			s = s[i+1:]
		}
		png, _ = base64.StdEncoding.DecodeString(s)
	}
	if len(png) < 8 || !bytes.Equal(png[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}) {
		writeJSON(w, 400, map[string]any{"error": "签名图片不是 PNG"})
		return
	}
	_, rec, err := signatureTemplate()
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": err.Error()})
		return
	}
	base, err := signatureBase(rec)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	tb := `{"business":"map","ispType":"tos"}`
	st, text, sendErr := proxySaved(rec, "POST", base+"/material-center/material/v1/token", &tb, 20*time.Second)
	if sendErr != nil {
		writeJSON(w, 502, map[string]any{"error": "获取上传凭证失败：" + sendErr.Error()})
		return
	}
	var tok struct {
		Status struct {
			Code json.Number `json:"code"`
			Desc string      `json:"desc"`
		} `json:"status"`
		Data map[string]any `json:"data"`
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	if err := dec.Decode(&tok); err != nil || tok.Status.Code.String() != "200" {
		writeJSON(w, 502, map[string]any{"error": "获取上传凭证失败", "httpStatus": st, "code": tok.Status.Code.String(), "desc": tok.Status.Desc})
		return
	}
	t, _ := tok.Data["tosTokenResponse"].(map[string]any)
	if t == nil {
		keys := []string{}
		for k := range tok.Data {
			keys = append(keys, k)
		}
		writeJSON(w, 502, map[string]any{"error": "上传凭证里没有 tosTokenResponse", "dataKeys": keys})
		return
	}
	ak, sk, sts := anyStr(t["accessKeyId"]), anyStr(t["accessKeySecret"]), anyStr(t["securityToken"])
	region, bucket, host := anyStr(t["region"]), anyStr(t["bucket"]), anyStr(t["host"])
	businessPath, uploadDate := anyStr(t["businessPath"]), anyStr(t["uploadDate"])
	if ak == "" || sk == "" || bucket == "" || host == "" {
		keys := []string{}
		for k := range t {
			keys = append(keys, k)
		}
		writeJSON(w, 502, map[string]any{"error": "上传凭证字段不完整", "tokenKeys": keys})
		return
	}
	key := businessPath + uploadDate + randHex(16) + ".png"

	now := time.Now().UTC()
	dateCompact := now.Format("20060102T150405") + "Z"
	day := dateCompact[:8]
	expiration := now.Add(3600 * time.Second).Format("2006-01-02T15:04:05.000Z")
	fields := [][2]string{
		{"success_action_status", "201"},
		{"key", key},
		{"x-tos-algorithm", "TOS4-HMAC-SHA256"},
		{"x-tos-date", dateCompact},
		{"x-tos-credential", ak + "/" + day + "/" + region + "/tos/request"},
	}
	if sts != "" {
		fields = append(fields, [2]string{"x-tos-security-token", sts})
	}
	conds := []any{map[string]string{"bucket": bucket}}
	for _, f := range fields {
		conds = append(conds, map[string]string{f[0]: f[1]})
	}
	policyJSON, _ := json.Marshal(map[string]any{"expiration": expiration, "conditions": conds})
	policy := base64.StdEncoding.EncodeToString(policyJSON)
	k := hmacSHA256([]byte(sk), day)
	k = hmacSHA256(k, region)
	k = hmacSHA256(k, "tos")
	k = hmacSHA256(k, "request")
	sig := hex.EncodeToString(hmacSHA256(k, policy))

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, f := range fields {
		_ = mw.WriteField(f[0], f[1])
	}
	_ = mw.WriteField("policy", policy)
	_ = mw.WriteField("x-tos-signature", sig)
	fw, _ := mw.CreateFormFile("file", "signature.png")
	_, _ = fw.Write(png)
	_ = mw.Close()

	// 小程序用 encodeURIComponent(key)，斜杠也会编码
	postURL := host + strings.ReplaceAll(url.QueryEscape(key), "+", "%20")
	req, err := http.NewRequest("POST", postURL, &buf)
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := directClient(30 * time.Second).Do(req)
	if err != nil {
		writeJSON(w, 502, map[string]any{"error": "上传签名失败：" + err.Error()})
		return
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 100_000))
	if resp.StatusCode != 201 && resp.StatusCode != 204 && resp.StatusCode != 200 {
		msg := string(rb)
		if len(msg) > 600 {
			msg = msg[:600]
		}
		writeJSON(w, 502, map[string]any{"error": fmt.Sprintf("上传签名失败（HTTP %d）", resp.StatusCode), "detail": msg})
		return
	}
	writeJSON(w, 200, map[string]any{
		"signatureUrl": host + key,
		"key":          key,
		"host":         host,
		"size":         len(png),
	})
}
