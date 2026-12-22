package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// 活动模块登录身份：与 ../auth-profile/profiles 共用配置目录与 JSON 格式。
// 选中身份后，活动相关请求会覆盖模板里的 Authorization / X-DT-accessToken。

const (
	authProfileDefault = "" // 空 = 使用已保存请求里的登录头
	authHeaderAuth     = "Authorization"
	authHeaderXDT      = "X-DT-accessToken"
)

var (
	authNameRe = regexp.MustCompile(`^[A-Za-z0-9_\-\p{Han}]{1,64}$`)
	authStateMu sync.Mutex
)

type authProfileSource struct {
	File              string `json:"file,omitempty"`
	Exporter          string `json:"exporter,omitempty"`
	Host              string `json:"host,omitempty"`
	EntryTime         string `json:"entryTime,omitempty"`
	EntryPath         string `json:"entryPath,omitempty"`
	MatchedEntries    int    `json:"matchedEntries,omitempty"`
	DistinctAuthSets  int    `json:"distinctAuthSets,omitempty"`
}

type authProfileFile struct {
	Name      string             `json:"name"`
	CreatedAt string             `json:"createdAt"`
	Note      string             `json:"note,omitempty"`
	Source    authProfileSource  `json:"source,omitempty"`
	Headers   map[string]string  `json:"headers"`
}

type authSelectionState struct {
	Current string `json:"current"` // 配置名；空字符串表示「已保存请求中的登录」
}

type authProfileSummary struct {
	Name              string            `json:"name"`
	CreatedAt         string            `json:"createdAt"`
	Note              string            `json:"note,omitempty"`
	SourceFile        string            `json:"sourceFile,omitempty"`
	Exporter          string            `json:"exporter,omitempty"`
	HasAuthorization  bool              `json:"hasAuthorization"`
	HasXDTAccessToken bool              `json:"hasXDTAccessToken"`
	Headers           map[string]string `json:"headers"` // 本地页面可原文显示
	AuthFingerprint   string            `json:"authFingerprint,omitempty"`
	XDTFingerprint    string            `json:"xdtFingerprint,omitempty"`
}

func authProfilesDir() string {
	// api-console 的上一级是 jingxiaobao，旁边就是 auth-profile
	return filepath.Clean(filepath.Join(rootDir, "..", "auth-profile", "profiles"))
}

func authSelectionPath() string {
	return filepath.Join(rootDir, "activity-auth.json")
}

func ensureAuthProfilesDir() error {
	d := authProfilesDir()
	if err := os.MkdirAll(d, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(d, 0o700)
	return nil
}

func fingerprintSecret(v string) string {
	if v == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])[:12]
}

func loadAuthSelection() (authSelectionState, error) {
	var st authSelectionState
	if db() != nil {
		var s DBSetting
		if err := db().First(&s, "key = ?", "current_auth_profile").Error; err == nil {
			st.Current = s.Value
			return st, nil
		}
	}
	b, err := os.ReadFile(authSelectionPath())
	if err != nil {
		if os.IsNotExist(err) {
			return st, nil
		}
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, err
	}
	return st, nil
}

func saveAuthSelection(st authSelectionState) error {
	if db() != nil {
		if err := db().Save(&DBSetting{Key: "current_auth_profile", Value: st.Current}).Error; err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := authSelectionPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, authSelectionPath())
}

func currentAuthProfileName() string {
	authStateMu.Lock()
	defer authStateMu.Unlock()
	st, err := loadAuthSelection()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(st.Current)
}

func setCurrentAuthProfileName(name string) error {
	name = strings.TrimSpace(name)
	if name != "" {
		if !authNameRe.MatchString(name) {
			return fmt.Errorf("配置名只能包含字母、数字、下划线、短横线和中文，长度 1–64")
		}
		if _, err := loadAuthProfileByName(name); err != nil {
			return fmt.Errorf("没有名为 %s 的配置", name)
		}
	}
	authStateMu.Lock()
	defer authStateMu.Unlock()
	return saveAuthSelection(authSelectionState{Current: name})
}

func loadAuthProfileByName(name string) (*authProfileFile, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, fmt.Errorf("配置名为空")
	}
	if !authNameRe.MatchString(name) {
		return nil, fmt.Errorf("配置名不合法")
	}
	if db() != nil {
		var row DBAuthProfile
		if err := db().First(&row, "name = ?", name).Error; err == nil {
			pf := &authProfileFile{Name: row.Name, Note: row.Note, CreatedAt: row.CreatedAt, Headers: map[string]string{}}
			_ = json.Unmarshal([]byte(row.HeadersJSON), &pf.Headers)
			if pf.Headers == nil {
				pf.Headers = map[string]string{}
			}
			_ = json.Unmarshal([]byte(row.SourceJSON), &pf.Source)
			return pf, nil
		}
	}
	p := filepath.Join(authProfilesDir(), name+".json")
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var pf authProfileFile
	if err := json.Unmarshal(b, &pf); err != nil {
		return nil, err
	}
	if pf.Headers == nil {
		pf.Headers = map[string]string{}
	}
	if pf.Name == "" {
		pf.Name = name
	}
	return &pf, nil
}

func summarizeAuthProfile(pf *authProfileFile) authProfileSummary {
	auth := pf.Headers[authHeaderAuth]
	xdt := pf.Headers[authHeaderXDT]
	srcFile := pf.Source.File
	if srcFile != "" {
		srcFile = filepath.Base(srcFile)
	}
	return authProfileSummary{
		Name:              pf.Name,
		CreatedAt:         pf.CreatedAt,
		Note:              pf.Note,
		SourceFile:        srcFile,
		Exporter:          pf.Source.Exporter,
		HasAuthorization:  auth != "",
		HasXDTAccessToken: xdt != "",
		Headers:           pf.Headers,
		AuthFingerprint:   fingerprintSecret(auth),
		XDTFingerprint:    fingerprintSecret(xdt),
	}
}

func listAuthProfiles() ([]authProfileSummary, error) {
	if err := ensureAuthProfilesDir(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(authProfilesDir())
	if err != nil {
		return nil, err
	}
	var out []authProfileSummary
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".json")
		pf, err := loadAuthProfileByName(name)
		if err != nil {
			continue
		}
		out = append(out, summarizeAuthProfile(pf))
	}
	// 发布版被拷到没有 auth-profile/profiles 目录的机器上时，补充数据库里保存的登录身份
	if releaseBuild && db() != nil {
		seen := map[string]bool{}
		for _, s := range out {
			seen[s.Name] = true
		}
		var rows []DBAuthProfile
		if err := db().Order("name asc").Find(&rows).Error; err == nil {
			for _, row := range rows {
				if seen[row.Name] {
					continue
				}
				if pf, err := loadAuthProfileByName(row.Name); err == nil {
					out = append(out, summarizeAuthProfile(pf))
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// applyAuthProfileToHeaders：用当前选中身份覆盖登录头。
// 与 auth_profile.py call 一致：登录头一律由配置决定；配置没有的登录头会从请求里去掉，避免混用。
func applyAuthProfileToHeaders(h http.Header) (profile string, applied []string) {
	name := currentAuthProfileName()
	if name == "" {
		return "", nil
	}
	pf, err := loadAuthProfileByName(name)
	if err != nil || pf == nil {
		return name, nil
	}
	h.Del(authHeaderAuth)
	h.Del(authHeaderXDT)
	if v := pf.Headers[authHeaderAuth]; v != "" {
		h.Set(authHeaderAuth, v)
		applied = append(applied, authHeaderAuth)
	}
	if v := pf.Headers[authHeaderXDT]; v != "" {
		h.Set(authHeaderXDT, v)
		applied = append(applied, authHeaderXDT)
	}
	return name, applied
}

func authHeaderFingerprints(h http.Header) map[string]string {
	out := map[string]string{}
	if v := h.Get(authHeaderAuth); v != "" {
		out[authHeaderAuth] = fingerprintSecret(v)
	}
	if v := h.Get(authHeaderXDT); v != "" {
		out[authHeaderXDT] = fingerprintSecret(v)
	}
	return out
}

// ---- HAR 提取（与 auth_profile.py extract 同格式，写回同一 profiles 目录）----

type harRoot struct {
	Log struct {
		Creator struct {
			Name string `json:"name"`
		} `json:"creator"`
		Entries []harEntry `json:"entries"`
	} `json:"log"`
}

type harEntry struct {
	StartedDateTime string `json:"startedDateTime"`
	Request         struct {
		Method  string `json:"method"`
		URL     string `json:"url"`
		Headers []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"headers"`
	} `json:"request"`
	Response struct {
		Status int `json:"status"`
	} `json:"response"`
}

type harCandidate struct {
	Time string
	Path string
	Auth string
	XDT  string
}

func extractAuthFromHAR(harBytes []byte, host, pick, name, note, sourcePath string, force bool) (*authProfileFile, error) {
	if !authNameRe.MatchString(name) {
		return nil, fmt.Errorf("配置名只能包含字母、数字、下划线、短横线和中文，长度 1–64")
	}
	if host == "" {
		host = "api.3ren.cn"
	}
	if pick == "" {
		pick = "latest"
	}
	var har harRoot
	if err := json.Unmarshal(harBytes, &har); err != nil {
		return nil, fmt.Errorf("不是可解析的 HAR 文件：%v", err)
	}
	creator := har.Log.Creator.Name
	if creator == "" {
		creator = "未知"
	}
	total := len(har.Log.Entries)
	connect := 0
	hostEntries := 0
	var candidates []harCandidate
	for _, e := range har.Log.Entries {
		if strings.EqualFold(e.Request.Method, "CONNECT") {
			connect++
			continue
		}
		u, err := url.Parse(e.Request.URL)
		if err != nil {
			continue
		}
		if host != "" && u.Hostname() != host {
			continue
		}
		hostEntries++
		hm := map[string]string{}
		for _, h := range e.Request.Headers {
			hm[strings.ToLower(h.Name)] = h.Value
		}
		auth := hm["authorization"]
		xdt := hm["x-dt-accesstoken"]
		if auth == "" && xdt == "" {
			continue
		}
		candidates = append(candidates, harCandidate{
			Time: e.StartedDateTime,
			Path: u.Path,
			Auth: auth,
			XDT:  xdt,
		})
	}
	if len(candidates) == 0 {
		msg := fmt.Sprintf("HAR（导出工具：%s）里没有找到带登录头的 %s 请求。共 %d 条，其中 CONNECT %d 条，%s 已解密请求 %d 条。",
			creator, host, total, connect, host, hostEntries)
		if connect > 0 && hostEntries == 0 {
			msg += " 只有 CONNECT 说明 HTTPS 没有被解密：需要安装并信任抓包工具的 CA 证书，并对相关域名开启 SSL 解密后再抓一次。"
		}
		return nil, fmt.Errorf("%s", msg)
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].Time < candidates[j].Time })
	var chosen harCandidate
	switch pick {
	case "latest":
		chosen = candidates[len(candidates)-1]
	case "first":
		chosen = candidates[0]
	default:
		var idx int
		if _, err := fmt.Sscanf(pick, "%d", &idx); err != nil || idx < 0 || idx >= len(candidates) {
			return nil, fmt.Errorf("pick 只能是 latest、first 或候选序号（从 0 开始）")
		}
		chosen = candidates[idx]
	}
	distinct := map[string]struct{}{}
	for _, c := range candidates {
		distinct[c.Auth+"|"+c.XDT] = struct{}{}
	}
	headers := map[string]string{}
	if chosen.Auth != "" {
		headers[authHeaderAuth] = chosen.Auth
	}
	if chosen.XDT != "" {
		headers[authHeaderXDT] = chosen.XDT
	}
	if err := ensureAuthProfilesDir(); err != nil {
		return nil, err
	}
	outPath := filepath.Join(authProfilesDir(), name+".json")
	if _, err := os.Stat(outPath); err == nil && !force {
		return nil, fmt.Errorf("配置 %s 已存在，勾选覆盖后再导入", name)
	}
	if sourcePath == "" {
		sourcePath = "(upload).har"
	}
	pf := &authProfileFile{
		Name:      name,
		CreatedAt: time.Now().Format(time.RFC3339),
		Note:      note,
		Source: authProfileSource{
			File:             sourcePath,
			Exporter:         creator,
			Host:             host,
			EntryTime:        chosen.Time,
			EntryPath:        chosen.Path,
			MatchedEntries:   len(candidates),
			DistinctAuthSets: len(distinct),
		},
		Headers: headers,
	}
	b, err := json.MarshalIndent(pf, "", "  ")
	if err != nil {
		return nil, err
	}
	tmp := outPath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return nil, err
	}
	_ = os.Chmod(tmp, 0o600)
	if err := os.Rename(tmp, outPath); err != nil {
		return nil, err
	}
	_ = os.Chmod(outPath, 0o600)
	return pf, nil
}

// ---- HTTP handlers ----

func handleActivityAuth(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/activity/auth")
	path = strings.Trim(path, "/")
	switch {
	case path == "" || path == "list":
		if r.Method != http.MethodGet {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		handleAuthList(w, r)
	case path == "current":
		switch r.Method {
		case http.MethodGet:
			handleAuthList(w, r) // 同一份信息
		case http.MethodPut, http.MethodPost:
			handleAuthSetCurrent(w, r)
		default:
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
		}
	case path == "import":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		handleAuthImport(w, r)
	case path == "validate":
		if r.Method != http.MethodPost && r.Method != http.MethodGet {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		handleAuthValidate(w, r)
	case strings.HasPrefix(path, "profile/"):
		name := strings.TrimPrefix(path, "profile/")
		if r.Method != http.MethodGet {
			writeJSON(w, 405, map[string]any{"error": "方法不允许"})
			return
		}
		pf, err := loadAuthProfileByName(name)
		if err != nil {
			writeJSON(w, 404, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, 200, summarizeAuthProfile(pf))
	default:
		writeJSON(w, 404, map[string]any{"error": "没有这个地址"})
	}
}

func handleAuthList(w http.ResponseWriter, r *http.Request) {
	list, err := listAuthProfiles()
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	cur := currentAuthProfileName()
	var current any
	if cur == "" {
		current = map[string]any{
			"mode":        "saved",
			"name":        "",
			"label":       "已保存请求中的登录",
			"description": "使用活动模板记录里自带的 Authorization / X-DT-accessToken，不覆盖。",
		}
	} else {
		pf, err := loadAuthProfileByName(cur)
		if err != nil {
			current = map[string]any{"mode": "profile", "name": cur, "missing": true, "error": err.Error()}
		} else {
			s := summarizeAuthProfile(pf)
			current = map[string]any{
				"mode":              "profile",
				"name":              s.Name,
				"label":             s.Name,
				"hasAuthorization":  s.HasAuthorization,
				"hasXDTAccessToken": s.HasXDTAccessToken,
				"headers":           s.Headers,
				"authFingerprint":   s.AuthFingerprint,
				"xdtFingerprint":    s.XDTFingerprint,
				"note":              s.Note,
				"sourceFile":        s.SourceFile,
			}
		}
	}
	writeJSON(w, 200, map[string]any{
		"profilesDir": authProfilesDir(),
		"current":     current,
		"profiles":    list,
		"guide":       authGuideText(),
	})
}

func handleAuthSetCurrent(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 100_000))
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": "读取失败"})
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSON(w, 400, map[string]any{"error": "参数格式不对"})
			return
		}
	}
	if err := setCurrentAuthProfileName(req.Name); err != nil {
		writeJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	handleAuthList(w, r)
}

func handleAuthImport(w http.ResponseWriter, r *http.Request) {
	ct := r.Header.Get("Content-Type")
	var (
		name, note, pick, host, sourceName string
		force                              bool
		harBytes                           []byte
	)
	pick = "latest"
	host = "api.3ren.cn"
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			writeJSON(w, 400, map[string]any{"error": "上传解析失败：" + err.Error()})
			return
		}
		name = strings.TrimSpace(r.FormValue("name"))
		note = r.FormValue("note")
		if v := r.FormValue("pick"); v != "" {
			pick = v
		}
		if v := r.FormValue("host"); v != "" {
			host = v
		}
		force = r.FormValue("force") == "1" || r.FormValue("force") == "true"
		f, hdr, err := r.FormFile("har")
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": "请上传 HAR 文件（字段名 har）"})
			return
		}
		defer f.Close()
		sourceName = hdr.Filename
		harBytes, err = io.ReadAll(io.LimitReader(f, 64<<20))
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": "读取 HAR 失败"})
			return
		}
	} else {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": "读取失败"})
			return
		}
		var req struct {
			Name   string          `json:"name"`
			Note   string          `json:"note"`
			Pick   string          `json:"pick"`
			Host   string          `json:"host"`
			Force  bool            `json:"force"`
			HAR    json.RawMessage `json:"har"`
			Source string          `json:"source"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSON(w, 400, map[string]any{"error": "参数格式不对"})
			return
		}
		name = strings.TrimSpace(req.Name)
		note = req.Note
		if req.Pick != "" {
			pick = req.Pick
		}
		if req.Host != "" {
			host = req.Host
		}
		force = req.Force
		sourceName = req.Source
		if len(req.HAR) == 0 {
			writeJSON(w, 400, map[string]any{"error": "缺少 har 内容"})
			return
		}
		// 允许 har 是对象或 base64 字符串
		var asStr string
		if err := json.Unmarshal(req.HAR, &asStr); err == nil {
			decoded, err := base64.StdEncoding.DecodeString(asStr)
			if err != nil {
				harBytes = []byte(asStr)
			} else {
				harBytes = decoded
			}
		} else {
			harBytes = req.HAR
		}
	}
	if name == "" {
		writeJSON(w, 400, map[string]any{"error": "请填写配置名"})
		return
	}
	pf, err := extractAuthFromHAR(harBytes, host, pick, name, note, sourceName, force)
	if err != nil {
		writeJSON(w, 400, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"profile": summarizeAuthProfile(pf),
		"path":    filepath.Join(authProfilesDir(), name+".json"),
	})
}

func handleAuthValidate(w http.ResponseWriter, r *http.Request) {
	// 只读：用当前身份请求「我的报名」，不改真实数据。
	it, rec, err := findTemplateByPath("getMyActivities")
	if err != nil {
		writeJSON(w, 404, map[string]any{"error": err.Error()})
		return
	}
	headers := buildHeaders(rec, false)
	profile, applied := applyAuthProfileToHeaders(headers)
	fps := authHeaderFingerprints(headers)
	status, text, sendErr := sendRequest(rec.Method, rec.URL, headers, nil, 20*time.Second)
	out := map[string]any{
		"templateId":   it.ID,
		"profile":      profile,
		"mode":         map[bool]string{true: "profile", false: "saved"}[profile != ""],
		"applied":      applied,
		"fingerprints": fps,
		"httpStatus":   status,
	}
	if sendErr != nil {
		out["ok"] = false
		out["error"] = sendErr.Error()
		writeJSON(w, 200, out)
		return
	}
	var parsed any
	_ = json.Unmarshal([]byte(text), &parsed)
	out["response"] = parsed
	ok := false
	if m, okm := parsed.(map[string]any); okm {
		if st, ok2 := m["status"].(map[string]any); ok2 {
			code := fmt.Sprint(st["code"])
			ok = code == "200"
			out["bizCode"] = code
			out["bizDesc"] = st["desc"]
		}
	}
	if status == 200 && ok {
		out["ok"] = true
	} else {
		out["ok"] = false
		if out["error"] == nil {
			out["error"] = "登录可能无效，或接口返回非成功状态"
		}
	}
	writeJSON(w, 200, out)
}

func authGuideText() []string {
	return []string{
		"登录身份只应来自对方知情同意提供的抓包，或你本人有权使用的账号。",
		"让对方在自己的微信里打开「育见京小宝」小程序并登录，随便点开「我的活动」等需要登录的页面。",
		"对方设备需设置好 Charles / Proxyman 等抓包代理，并信任证书、开启对该域名的 SSL 解密。",
		"导出为 HAR（Charles：File → Export Session → HTTP Archive；Proxyman：File → Export → HAR）。",
		"在本页「导入 HAR」：填写配置名、可选备注，上传 HAR，会写入 auth-profile/profiles，与命令行工具共用。",
		"在列表中选中某个身份后，搜索、详情、地区、我的报名、身份类型、最近报名、预约、取消预约都会使用该身份的登录头。",
		"选择「已保存请求中的登录」则恢复原来的行为，不覆盖模板记录里的头。",
		"可用「校验当前身份」只读调用「我的报名」，确认登录是否有效；不会报名或取消报名。",
		"用完请删除对应配置，并请对方重新登录，让旧登录态失效。不要把配置文件发给别人或提交到仓库。",
	}
}


// applyNamedAuthProfileToHeaders：用指定登录身份覆盖登录头（自动预约多任务用）。
func applyNamedAuthProfileToHeaders(h http.Header, name string) (profile string, applied []string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return applyAuthProfileToHeaders(h)
	}
	pf, err := loadAuthProfileByName(name)
	if err != nil || pf == nil {
		return name, nil
	}
	h.Del(authHeaderAuth)
	h.Del(authHeaderXDT)
	if v := pf.Headers[authHeaderAuth]; v != "" {
		h.Set(authHeaderAuth, v)
		applied = append(applied, authHeaderAuth)
	}
	if v := pf.Headers[authHeaderXDT]; v != "" {
		h.Set(authHeaderXDT, v)
		applied = append(applied, authHeaderXDT)
	}
	return name, applied
}


func dbSaveAuthProfile(pf *authProfileFile) error {
	if db() == nil || pf == nil {
		return nil
	}
	hj, _ := json.Marshal(pf.Headers)
	sj, _ := json.Marshal(pf.Source)
	return db().Save(&DBAuthProfile{
		Name: pf.Name, Note: pf.Note, SourceJSON: string(sj), HeadersJSON: string(hj),
		CreatedAt: pf.CreatedAt, UpdatedAt: time.Now(),
	}).Error
}
