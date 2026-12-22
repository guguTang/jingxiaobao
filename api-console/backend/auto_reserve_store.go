package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// 自动预约配置与监控记录持久化，目录：<root>/auto-reserve/
// 服务重启后配置和日志仍在。

const (
	autoReserveDirName       = "auto-reserve"
	autoReserveConfigFile    = "config.json"
	autoReserveLogsFile      = "logs.json"
	autoReserveSignatureFile = "signature.png"
	autoReserveMaxLogs       = 100
)

// AutoReserveOrg 监控的园所。字段来自搜索接口 poi/getSimplePage 返回的 orgId / orgName。
type AutoReserveOrg struct {
	OrgID   string `json:"orgId"`
	OrgName string `json:"orgName"`
}

// AutoReserveConfig 自动预约配置。
type AutoReserveConfig struct {
	// Enabled 为 true 时后台监控循环会跑；保存后立刻生效。
	Enabled bool `json:"enabled"`
	// DryRun 为 true 时只发现活动并组装报名请求，不调用真实报名（也不上传签名）。默认 true。
	DryRun bool `json:"dryRun"`
	// IntervalSeconds 轮询间隔，最小 15 秒。
	IntervalSeconds int `json:"intervalSeconds"`

	// 区域：与活动搜索页一致，对应搜索 body 的 pcode / citycode / adcode。
	RegionPath   []int    `json:"regionPath"`
	RegionLabels []string `json:"regionLabels"`

	// 园所：按搜索结果的 orgId 过滤。为空表示该区域下不限园所（仍受区域约束）。
	Orgs []AutoReserveOrg `json:"orgs"`

	// 报名配置
	ContactName        string   `json:"contactName"`
	ParentIdentityList []string `json:"parentIdentityList"`
	// SignatureImageName 相对 auto-reserve/ 的文件名；有需签字文件时用这张图。
	SignatureImageName string `json:"signatureImageName"`

	// 以下为「将使用的值」展示/回退：配置里没有时从上次报名或家长信息取。
	ContactPhone string `json:"contactPhone"`
	Address      string `json:"address"`
	District     string `json:"district"`
	ProvID       any    `json:"provId"`
	CityID       any    `json:"cityId"`
	AreaID       any    `json:"areaId"`
	StreetID     any    `json:"streetId"`

	// UpcomingWindowHours：活动列表显示「多久以后可以预约」的活动，单位小时。nil 表示未配置，按 24 小时。
	UpcomingWindowHours *int `json:"upcomingWindowHours"`

	// 监控范围里的人员限制：孩子年龄（岁）、孩子人数、家长人数。nil 表示不限制。
	LimitChildAge    *float64 `json:"limitChildAge"`
	LimitBabyCount   *int     `json:"limitBabyCount"`
	LimitParentCount *int     `json:"limitParentCount"`

	UpdatedAt string `json:"updatedAt"`
}

type AutoReserveLogEntry struct {
	ID             string         `json:"id"`
	At             string         `json:"at"`
	Level          string         `json:"level"` // info / success / fail / skip
	ActivityID     string         `json:"activityId,omitempty"`
	ActivityName   string         `json:"activityName,omitempty"`
	OrgID          string         `json:"orgId,omitempty"`
	OrgName        string         `json:"orgName,omitempty"`
	Waiting        bool           `json:"waiting,omitempty"`
	DryRun         bool           `json:"dryRun,omitempty"`
	Message        string         `json:"message"`
	PayloadSummary map[string]any `json:"payloadSummary,omitempty"`
}

type autoReserveStore struct {
	mu   sync.Mutex
	cfg  AutoReserveConfig
	logs []AutoReserveLogEntry
	// done：只有「正式报名成功」或「确定以后也不该再报」（已报名、候补中、已请求加场、报名已结束、活动已开始/已结束）才写入。
	done map[string]string // activityId -> registered / closed
	// drySeen：演练模式下已组装成功的活动，只用于演练时不重复记同一条演练成功；正式模式不看它。
	drySeen map[string]string
}

var arStore = &autoReserveStore{
	done:    map[string]string{},
	drySeen: map[string]string{},
	cfg: AutoReserveConfig{
		DryRun:             true,
		IntervalSeconds:    60,
		Orgs:               []AutoReserveOrg{},
		RegionPath:         []int{},
		RegionLabels:       []string{},
		ParentIdentityList: []string{},
	},
}

func autoReserveDir() string {
	return filepath.Join(rootDir, autoReserveDirName)
}

func autoReserveEnsureDir() error {
	return os.MkdirAll(autoReserveDir(), 0o755)
}

func (s *autoReserveStore) load() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := autoReserveEnsureDir(); err != nil {
		return err
	}
	cfgPath := filepath.Join(autoReserveDir(), autoReserveConfigFile)
	if b, err := os.ReadFile(cfgPath); err == nil {
		var c AutoReserveConfig
		if json.Unmarshal(b, &c) == nil {
			if c.IntervalSeconds < 15 {
				c.IntervalSeconds = 15
			}
			if c.Orgs == nil {
				c.Orgs = []AutoReserveOrg{}
			}
			if c.RegionPath == nil {
				c.RegionPath = []int{}
			}
			if c.ParentIdentityList == nil {
				c.ParentIdentityList = []string{}
			}
			s.cfg = c
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	logsPath := filepath.Join(autoReserveDir(), autoReserveLogsFile)
	if b, err := os.ReadFile(logsPath); err == nil {
		var wrap struct {
			Logs []AutoReserveLogEntry `json:"logs"`
			Done    map[string]string     `json:"done"`
			DrySeen map[string]string     `json:"drySeen"`
		}
		if json.Unmarshal(b, &wrap) == nil {
			if wrap.Logs != nil {
				s.logs = wrap.Logs
			}
			if wrap.Done != nil {
				s.done = wrap.Done
			}
			if wrap.DrySeen != nil {
				s.drySeen = wrap.DrySeen
			}
			// 迁移旧数据：旧版本把演练成功、以及「未到报名时间」这类临时跳过也写进了 done，会挡住之后的正式报名。
			if s.migrateDoneLocked(wrap.Logs) {
				_ = s.saveLogsLocked()
			}
		}
	}
	return nil
}

func (s *autoReserveStore) saveConfigLocked() error {
	if err := autoReserveEnsureDir(); err != nil {
		return err
	}
	s.cfg.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	b, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(autoReserveDir(), autoReserveConfigFile), b, 0o600)
}

func (s *autoReserveStore) saveLogsLocked() error {
	if err := autoReserveEnsureDir(); err != nil {
		return err
	}
	wrap := map[string]any{"logs": s.logs, "done": s.done, "drySeen": s.drySeen}
	b, err := json.MarshalIndent(wrap, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(autoReserveDir(), autoReserveLogsFile), b, 0o600)
}

func (s *autoReserveStore) getConfig() AutoReserveConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

func (s *autoReserveStore) setConfig(c AutoReserveConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.IntervalSeconds < 15 {
		c.IntervalSeconds = 15
	}
	if c.Orgs == nil {
		c.Orgs = []AutoReserveOrg{}
	}
	if c.RegionPath == nil {
		c.RegionPath = []int{}
	}
	if c.ParentIdentityList == nil {
		c.ParentIdentityList = []string{}
	}
	s.cfg = c
	return s.saveConfigLocked()
}

func (s *autoReserveStore) appendLog(e AutoReserveLogEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.At == "" {
		e.At = time.Now().Format("2006-01-02 15:04:05")
	}
	if e.ID == "" {
		e.ID = time.Now().Format("150405") + "-" + randHex(3)
	}
	s.logs = append([]AutoReserveLogEntry{e}, s.logs...)
	if len(s.logs) > autoReserveMaxLogs {
		s.logs = s.logs[:autoReserveMaxLogs]
	}
	// 写日志不再顺带写 done；done 只由 markDone 在正式成功或确定不可再报时写入。
	_ = s.saveLogsLocked()
}

// migrateDoneLocked 清理旧版本写入 done 的演练成功和临时跳过。返回是否有改动。
func (s *autoReserveStore) migrateDoneLocked(logs []AutoReserveLogEntry) bool {
	changed := false
	for id, st := range s.done {
		// 该活动最近一条 success / skip 日志（logs 新的在前）
		var last *AutoReserveLogEntry
		for i := range logs {
			e := &logs[i]
			if e.ActivityID == id && (e.Level == "success" || e.Level == "skip") {
				last = e
				break
			}
		}
		switch st {
		case "success":
			// 正式成功的日志 DryRun=false；演练成功 DryRun=true
			if last == nil || last.Level != "success" || last.DryRun {
				delete(s.done, id)
				s.drySeen[id] = "dry"
				changed = true
			}
		case "skip":
			if last != nil && strings.Contains(last.Message, "未到报名时间") {
				delete(s.done, id)
				changed = true
			}
		}
	}
	return changed
}

func (s *autoReserveStore) isDrySeen(activityID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.drySeen[activityID]
	return ok
}

func (s *autoReserveStore) markDrySeen(activityID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drySeen[activityID] = "dry"
	_ = s.saveLogsLocked()
}

// shouldSkip 本轮是否跳过该活动：正式已处理的一律跳过；演练时已演练成功的也跳过（只影响演练）。
func (s *autoReserveStore) shouldSkip(activityID string, dryRun bool) bool {
	if s.isDone(activityID) {
		return true
	}
	return dryRun && s.isDrySeen(activityID)
}

func (s *autoReserveStore) listLogs(limit int) []AutoReserveLogEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 || limit > len(s.logs) {
		limit = len(s.logs)
	}
	out := make([]AutoReserveLogEntry, limit)
	copy(out, s.logs[:limit])
	return out
}

func (s *autoReserveStore) isDone(activityID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.done[activityID]
	return ok
}

func (s *autoReserveStore) markDone(activityID, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done[activityID] = status
	_ = s.saveLogsLocked()
}

func (s *autoReserveStore) clearLogs() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.logs = nil
	return s.saveLogsLocked()
}

func (s *autoReserveStore) clearDoneOnly() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done = map[string]string{}
	s.drySeen = map[string]string{}
	return s.saveLogsLocked()
}

func (s *autoReserveStore) signaturePath() string {
	s.mu.Lock()
	name := s.cfg.SignatureImageName
	s.mu.Unlock()
	if name == "" {
		name = autoReserveSignatureFile
	}
	return filepath.Join(autoReserveDir(), filepath.Base(name))
}

func (s *autoReserveStore) hasSignatureFile() bool {
	p := s.signaturePath()
	st, err := os.Stat(p)
	return err == nil && st.Size() > 0
}
