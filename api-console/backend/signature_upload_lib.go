package main

import (
	"bytes"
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

// uploadSignaturePNGBytes 把 PNG 上传到 TOS，返回 signatureUrl。供报名弹窗与自动预约共用。
func uploadSignaturePNGBytes(png []byte) (signatureURL string, key string, hostOut string, err error) {
	return uploadSignaturePNGBytesAs(png, "")
}

func uploadSignaturePNGBytesAs(png []byte, account string) (signatureURL string, key string, hostOut string, err error) {
	if len(png) < 8 || !bytes.Equal(png[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}) {
		return "", "", "", fmt.Errorf("签名图片不是 PNG")
	}
	_, rec, err := signatureTemplate()
	if err != nil {
		return "", "", "", err
	}
	base, err := signatureBase(rec)
	if err != nil {
		return "", "", "", err
	}
	tb := `{"business":"map","ispType":"tos"}`
	st, text, sendErr := proxySavedAs(rec, "POST", base+"/material-center/material/v1/token", &tb, 20*time.Second, account)
	if sendErr != nil {
		return "", "", "", fmt.Errorf("获取上传凭证失败：%w", sendErr)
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
		return "", "", "", fmt.Errorf("获取上传凭证失败 HTTP %d code=%s desc=%s", st, tok.Status.Code.String(), tok.Status.Desc)
	}
	t, _ := tok.Data["tosTokenResponse"].(map[string]any)
	if t == nil {
		return "", "", "", fmt.Errorf("上传凭证里没有 tosTokenResponse")
	}
	ak, sk, sts := anyStr(t["accessKeyId"]), anyStr(t["accessKeySecret"]), anyStr(t["securityToken"])
	region, bucket, host := anyStr(t["region"]), anyStr(t["bucket"]), anyStr(t["host"])
	businessPath, uploadDate := anyStr(t["businessPath"]), anyStr(t["uploadDate"])
	if ak == "" || sk == "" || bucket == "" || host == "" {
		return "", "", "", fmt.Errorf("上传凭证字段不完整")
	}
	key = businessPath + uploadDate + randHex(16) + ".png"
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

	postURL := host + strings.ReplaceAll(url.QueryEscape(key), "+", "%20")
	req, err := http.NewRequest("POST", postURL, &buf)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := directClient(30 * time.Second).Do(req)
	if err != nil {
		return "", "", "", fmt.Errorf("上传签名失败：%w", err)
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 100_000))
	if resp.StatusCode != 201 && resp.StatusCode != 204 && resp.StatusCode != 200 {
		msg := string(rb)
		if len(msg) > 600 {
			msg = msg[:600]
		}
		return "", "", "", fmt.Errorf("上传签名失败（HTTP %d）%s", resp.StatusCode, msg)
	}
	return host + key, key, host, nil
}
