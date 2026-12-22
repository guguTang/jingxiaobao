package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// AutoReserveJobView 前端/API 使用的任务视图（配置跟账号；可同时多个）。
type AutoReserveJobView struct {
	ID                     uint             `json:"id"`
	Name                   string           `json:"name"`
	AccountName            string           `json:"accountName"`
	Enabled                bool             `json:"enabled"`
	DryRun                 bool             `json:"dryRun"`
	IntervalSeconds        int              `json:"intervalSeconds"`
	RegionPath             []int            `json:"regionPath"`
	RegionLabels           []string         `json:"regionLabels"`
	Orgs                   []AutoReserveOrg `json:"orgs"`
	ContactName            string           `json:"contactName"`
	ParentIdentityList     []string         `json:"parentIdentityList"`
	SignatureImageName     string           `json:"signatureImageName"`
	ContactPhone           string           `json:"contactPhone"`
	Address                string           `json:"address"`
	District               string           `json:"district"`
	ProvID                 any              `json:"provId"`
	CityID                 any              `json:"cityId"`
	AreaID                 any              `json:"areaId"`
	StreetID               any              `json:"streetId"`
	UpcomingWindowHours    *int             `json:"upcomingWindowHours"`
	LimitChildAge          *float64         `json:"limitChildAge"`
	LimitBabyCount         *int             `json:"limitBabyCount"`
	LimitParentCount       *int             `json:"limitParentCount"`
	UpdatedAt              string           `json:"updatedAt"`
	HasSignature           bool             `json:"hasSignature"`
	SourceJobID            uint             `json:"sourceJobId,omitempty"`
	SignatureTouched       bool             `json:"signatureTouched,omitempty"`
}

func jobRowToView(row DBAutoReserveJob, orgs []AutoReserveOrg) AutoReserveJobView {
	var regionPath []int
	var regionLabels []string
	var idents []string
	_ = json.Unmarshal([]byte(row.RegionPathJSON), &regionPath)
	_ = json.Unmarshal([]byte(row.RegionLabelsJSON), &regionLabels)
	_ = json.Unmarshal([]byte(row.ParentIdentityListJSON), &idents)
	if regionPath == nil {
		regionPath = []int{}
	}
	if regionLabels == nil {
		regionLabels = []string{}
	}
	if idents == nil {
		idents = []string{}
	}
	if orgs == nil {
		orgs = []AutoReserveOrg{}
	}
	v := AutoReserveJobView{
		ID: row.ID, Name: row.Name, AccountName: row.AccountName,
		Enabled: row.Enabled, DryRun: row.DryRun, IntervalSeconds: row.IntervalSeconds,
		RegionPath: regionPath, RegionLabels: regionLabels, Orgs: orgs,
		ContactName: row.ContactName, ParentIdentityList: idents,
		SignatureImageName: row.SignatureImageName,
		ContactPhone: row.ContactPhone, Address: row.Address, District: row.District,
		UpcomingWindowHours: row.UpcomingWindowHours,
		LimitChildAge: row.LimitChildAge, LimitBabyCount: row.LimitBabyCount, LimitParentCount: row.LimitParentCount,
		UpdatedAt: row.UpdatedAt.Format("2006-01-02 15:04:05"),
		HasSignature: len(row.SignatureImage) > 0,
	}
	if row.ProvID != "" {
		v.ProvID = parseLooseID(row.ProvID)
	}
	if row.CityID != "" {
		v.CityID = parseLooseID(row.CityID)
	}
	if row.AreaID != "" {
		v.AreaID = parseLooseID(row.AreaID)
	}
	if row.StreetID != "" {
		v.StreetID = parseLooseID(row.StreetID)
	}
	return v
}

func parseLooseID(s string) any {
	s = strings.TrimSpace(s)
	if s == "" || s == "<nil>" || s == "null" {
		return nil
	}
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	// 曾经用 fmt.Sprint 保存 JSON 数字时，大整数会变成 1.101080016e+09 这种写法。
	if f, err := strconv.ParseFloat(s, 64); err == nil && f == float64(int64(f)) && strings.ContainsAny(s, "eE") {
		return int(int64(f))
	}
	return s
}

// formatStoredID 把地区编号存成普通整数文本，避免 float64 被 fmt.Sprint 写成科学计数法。
func formatStoredID(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		s := strings.TrimSpace(t)
		if s == "" || s == "<nil>" || s == "null" {
			return ""
		}
		if n, err := strconv.Atoi(s); err == nil {
			return strconv.Itoa(n)
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil && f == float64(int64(f)) {
			return strconv.FormatInt(int64(f), 10)
		}
		return s
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case float32:
		f := float64(t)
		if f == float64(int64(f)) {
			return strconv.FormatInt(int64(f), 10)
		}
		return strconv.FormatFloat(f, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case json.Number:
		return formatStoredID(t.String())
	default:
		return formatStoredID(fmt.Sprint(t))
	}
}

func jobOrgs(jobID uint) []AutoReserveOrg {
	var rows []DBAutoReserveJobOrg
	db().Where("job_id = ?", jobID).Order("id asc").Find(&rows)
	out := make([]AutoReserveOrg, 0, len(rows))
	for _, r := range rows {
		out = append(out, AutoReserveOrg{OrgID: r.OrgID, OrgName: r.OrgName})
	}
	return out
}

func listAutoReserveJobs(account string) ([]AutoReserveJobView, error) {
	q := db().Model(&DBAutoReserveJob{}).Order("id asc")
	if strings.TrimSpace(account) != "" {
		q = q.Where("account_name = ?", strings.TrimSpace(account))
	}
	var rows []DBAutoReserveJob
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]AutoReserveJobView, 0, len(rows))
	for _, r := range rows {
		// avoid loading blob for list: HasSignature via length query would need Select; load full for simplicity
		out = append(out, jobRowToView(r, jobOrgs(r.ID)))
	}
	return out, nil
}

func getAutoReserveJob(id uint) (*AutoReserveJobView, *DBAutoReserveJob, error) {
	var row DBAutoReserveJob
	if err := db().First(&row, "id = ?", id).Error; err != nil {
		return nil, nil, err
	}
	v := jobRowToView(row, jobOrgs(row.ID))
	return &v, &row, nil
}

func jobViewToConfig(v AutoReserveJobView) AutoReserveConfig {
	return AutoReserveConfig{
		Enabled: v.Enabled, DryRun: v.DryRun, IntervalSeconds: v.IntervalSeconds,
		RegionPath: v.RegionPath, RegionLabels: v.RegionLabels, Orgs: v.Orgs,
		ContactName: v.ContactName, ParentIdentityList: v.ParentIdentityList,
		SignatureImageName: v.SignatureImageName,
		ContactPhone: v.ContactPhone, Address: v.Address, District: v.District,
		ProvID: v.ProvID, CityID: v.CityID, AreaID: v.AreaID, StreetID: v.StreetID,
		UpcomingWindowHours: v.UpcomingWindowHours, UpdatedAt: v.UpdatedAt,
		LimitChildAge: v.LimitChildAge, LimitBabyCount: v.LimitBabyCount, LimitParentCount: v.LimitParentCount,
	}
}

func createAutoReserveJob(v AutoReserveJobView) (*AutoReserveJobView, error) {
	if err := arValidatePeopleLimits(v); err != nil {
		return nil, err
	}
	v.AccountName = strings.TrimSpace(v.AccountName)
	if v.AccountName == "" {
		return nil, fmt.Errorf("请选择登录身份（账号）")
	}
	if _, err := loadAuthProfileByName(v.AccountName); err != nil {
		return nil, fmt.Errorf("登录身份不存在：%s", v.AccountName)
	}
	if strings.TrimSpace(v.Name) == "" {
		v.Name = v.AccountName + " 的预约"
	}
	if v.IntervalSeconds < 15 {
		v.IntervalSeconds = 60
	}
	// 安全默认：新建任务不自动开启真实报名
	if !v.DryRun && v.Enabled {
		// allow but caller should keep dryRun; we don't force
	}
	regionPath, _ := json.Marshal(v.RegionPath)
	regionLabels, _ := json.Marshal(v.RegionLabels)
	idents, _ := json.Marshal(v.ParentIdentityList)
	row := DBAutoReserveJob{
		Name: v.Name, AccountName: v.AccountName, Enabled: false, DryRun: true,
		IntervalSeconds: v.IntervalSeconds,
		RegionPathJSON: string(regionPath), RegionLabelsJSON: string(regionLabels),
		ContactName: v.ContactName, ParentIdentityListJSON: string(idents),
		ContactPhone: v.ContactPhone, Address: v.Address, District: v.District,
		ProvID: formatStoredID(v.ProvID), CityID: formatStoredID(v.CityID),
		AreaID: formatStoredID(v.AreaID), StreetID: formatStoredID(v.StreetID),
		UpcomingWindowHours: v.UpcomingWindowHours,
		LimitChildAge: v.LimitChildAge, LimitBabyCount: v.LimitBabyCount, LimitParentCount: v.LimitParentCount,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if v.DryRun == false {
		row.DryRun = false
	}
	// always start disabled; user must click start
	row.Enabled = false
	row.DryRun = v.DryRun
	if v.ProvID == nil {
		row.ProvID = ""
	}
	if v.CityID == nil {
		row.CityID = ""
	}
	if v.AreaID == nil {
		row.AreaID = ""
	}
	if v.StreetID == nil {
		row.StreetID = ""
	}
	// 签字图跟账号走：新建任务时，如果该账号已有签字图，复制过来。
	var src DBAutoReserveJob
	if err := db().Where("account_name = ?", v.AccountName).Order("updated_at desc").First(&src).Error; err == nil && len(src.SignatureImage) > 0 {
		row.SignatureImage = append([]byte(nil), src.SignatureImage...)
		row.SignatureImageName = src.SignatureImageName
	}
	if err := db().Create(&row).Error; err != nil {
		return nil, err
	}
	_ = replaceJobOrgs(row.ID, v.Orgs)
	view, _, err := getAutoReserveJob(row.ID)
	return view, err
}

func updateAutoReserveJob(id uint, v AutoReserveJobView) (*AutoReserveJobView, error) {
	if err := arValidatePeopleLimits(v); err != nil {
		return nil, err
	}
	var row DBAutoReserveJob
	if err := db().First(&row, "id = ?", id).Error; err != nil {
		return nil, fmt.Errorf("任务不存在")
	}
	prevAccount := row.AccountName
	if strings.TrimSpace(v.AccountName) != "" {
		if _, err := loadAuthProfileByName(v.AccountName); err != nil {
			return nil, fmt.Errorf("登录身份不存在：%s", v.AccountName)
		}
		row.AccountName = strings.TrimSpace(v.AccountName)
	}
	if strings.TrimSpace(v.Name) != "" {
		row.Name = strings.TrimSpace(v.Name)
	}
	row.DryRun = v.DryRun
	row.IntervalSeconds = v.IntervalSeconds
	if row.IntervalSeconds < 15 {
		row.IntervalSeconds = 15
	}
	rp, _ := json.Marshal(v.RegionPath)
	rl, _ := json.Marshal(v.RegionLabels)
	idents, _ := json.Marshal(v.ParentIdentityList)
	row.RegionPathJSON = string(rp)
	row.RegionLabelsJSON = string(rl)
	row.ContactName = v.ContactName
	row.ParentIdentityListJSON = string(idents)
	row.ContactPhone = v.ContactPhone
	row.Address = v.Address
	row.District = v.District
	row.UpcomingWindowHours = v.UpcomingWindowHours
	row.LimitChildAge, row.LimitBabyCount, row.LimitParentCount = v.LimitChildAge, v.LimitBabyCount, v.LimitParentCount
	row.ProvID, row.CityID, row.AreaID, row.StreetID = "", "", "", ""
	if v.ProvID != nil {
		row.ProvID = formatStoredID(v.ProvID)
	}
	if v.CityID != nil {
		row.CityID = formatStoredID(v.CityID)
	}
	if v.AreaID != nil {
		row.AreaID = formatStoredID(v.AreaID)
	}
	if v.StreetID != nil {
		row.StreetID = formatStoredID(v.StreetID)
	}
	row.UpdatedAt = time.Now()
	// 换了账号且用户没有自己改签字图：签字图换成新账号已有的；新账号没有则清空。
	if row.AccountName != prevAccount && !v.SignatureTouched {
		var src DBAutoReserveJob
		if err := db().Where("account_name = ? AND id <> ?", row.AccountName, id).Order("updated_at desc").First(&src).Error; err == nil && len(src.SignatureImage) > 0 {
			row.SignatureImage = append([]byte(nil), src.SignatureImage...)
			row.SignatureImageName = src.SignatureImageName
		} else {
			row.SignatureImage = nil
			row.SignatureImageName = ""
		}
	}
	// Enabled 不通过普通保存修改；走 start/stop
	if err := db().Save(&row).Error; err != nil {
		return nil, err
	}
	_ = replaceJobOrgs(id, v.Orgs)
	arBreakerResetJob(id, "任务已保存")
	arJobMonitor.ensureJob(id)
	view, _, err := getAutoReserveJob(id)
	return view, err
}

func replaceJobOrgs(jobID uint, orgs []AutoReserveOrg) error {
	db().Where("job_id = ?", jobID).Delete(&DBAutoReserveJobOrg{})
	for _, o := range orgs {
		if strings.TrimSpace(o.OrgID) == "" {
			continue
		}
		_ = db().Create(&DBAutoReserveJobOrg{JobID: jobID, OrgID: o.OrgID, OrgName: o.OrgName}).Error
	}
	return nil
}

func deleteAutoReserveJob(id uint) error {
	arJobMonitor.stopJob(id)
	db().Where("job_id = ?", id).Delete(&DBAutoReserveJobOrg{})
	db().Where("job_id = ?", id).Delete(&DBAutoReserveLog{})
	db().Where("job_id = ?", id).Delete(&DBAutoReserveDone{})
	db().Where("job_id = ?", id).Delete(&DBAutoReserveDrySeen{})
	db().Where("job_id = ?", id).Delete(&DBAutoReserveActivity{})
	db().Where("job_id = ?", id).Delete(&DBAutoReserveBreaker{})
	return db().Delete(&DBAutoReserveJob{}, "id = ?", id).Error
}

func setJobEnabled(id uint, enabled bool) (*AutoReserveJobView, error) {
	var row DBAutoReserveJob
	if err := db().First(&row, "id = ?", id).Error; err != nil {
		return nil, fmt.Errorf("任务不存在")
	}
	if enabled {
		view := jobRowToView(row, jobOrgs(id))
		miss := arMissingConfig(jobViewToConfig(view), false)
		if view.AccountName == "" {
			miss = append(miss, "登录身份")
		}
		if len(miss) > 0 {
			return nil, fmt.Errorf("缺关键配置，无法开始：" + strings.Join(miss, "、"))
		}
	}
	row.Enabled = enabled
	row.UpdatedAt = time.Now()
	if err := db().Save(&row).Error; err != nil {
		return nil, err
	}
	if enabled {
		arBreakerResetJob(id, "任务已重新开始")
	}
	arJobMonitor.ensureJob(id)
	view, _, err := getAutoReserveJob(id)
	return view, err
}

func latestJobDefaultsForAccount(account string) *AutoReserveJobView {
	account = strings.TrimSpace(account)
	if account == "" {
		return nil
	}
	var row DBAutoReserveJob
	if err := db().Where("account_name = ?", account).Order("updated_at desc").First(&row).Error; err != nil {
		return nil
	}
	v := jobRowToView(row, jobOrgs(row.ID))
	v.SourceJobID = row.ID
	v.ID = 0
	v.Enabled = false
	v.Name = account + " 的预约"
	return &v
}

func appendJobLog(jobID uint, e AutoReserveLogEntry) {
	at := time.Now()
	if e.At != "" {
		if t, err := time.ParseInLocation("2006-01-02 15:04:05", e.At, time.Local); err == nil {
			at = t
		}
	} else {
		e.At = at.Format("2006-01-02 15:04:05")
	}
	if e.ID == "" {
		e.ID = fmt.Sprintf("%d-%s", jobID, at.Format("150405")) + "-" + randHex(3)
	}
	ps, _ := json.Marshal(e.PayloadSummary)
	_ = db().Save(&DBAutoReserveLog{
		ID: e.ID, JobID: jobID, At: at, AtText: e.At, Level: e.Level,
		ActivityID: e.ActivityID, ActivityName: e.ActivityName,
		OrgID: e.OrgID, OrgName: e.OrgName, Waiting: e.Waiting, DryRun: e.DryRun,
		Message: e.Message, PayloadSummaryJSON: string(ps),
	}).Error
	// trim old
	var ids []string
	db().Model(&DBAutoReserveLog{}).Where("job_id = ?", jobID).Order("at desc").Offset(autoReserveMaxLogs).Pluck("id", &ids)
	if len(ids) > 0 {
		db().Where("id IN ?", ids).Delete(&DBAutoReserveLog{})
	}
}

// deleteJobLog 只删除指定任务下的指定一条日志。
func deleteJobLog(jobID uint, logID string) (int64, error) {
	res := db().Where("job_id = ? AND id = ?", jobID, logID).Delete(&DBAutoReserveLog{})
	return res.RowsAffected, res.Error
}

// clearJobLogs 只清空指定任务的日志，不动其他任务，也不动报名记录、任务配置。
func clearJobLogs(jobID uint) (int64, error) {
	res := db().Where("job_id = ?", jobID).Delete(&DBAutoReserveLog{})
	return res.RowsAffected, res.Error
}

func jobLogCount(jobID uint) int64 {
	var n int64
	db().Model(&DBAutoReserveLog{}).Where("job_id = ?", jobID).Count(&n)
	return n
}

func listJobLogs(jobID uint, limit int) []AutoReserveLogEntry {
	if limit <= 0 {
		limit = 100
	}
	var rows []DBAutoReserveLog
	db().Where("job_id = ?", jobID).Order("at desc").Limit(limit).Find(&rows)
	out := make([]AutoReserveLogEntry, 0, len(rows))
	for _, r := range rows {
		var ps map[string]any
		_ = json.Unmarshal([]byte(r.PayloadSummaryJSON), &ps)
		out = append(out, AutoReserveLogEntry{
			ID: r.ID, At: r.AtText, Level: r.Level, ActivityID: r.ActivityID, ActivityName: r.ActivityName,
			OrgID: r.OrgID, OrgName: r.OrgName, Waiting: r.Waiting, DryRun: r.DryRun,
			Message: r.Message, PayloadSummary: ps,
		})
	}
	return out
}

func jobIsDone(jobID uint, activityID string) bool {
	var n int64
	db().Model(&DBAutoReserveDone{}).Where("job_id = ? AND activity_id = ?", jobID, activityID).Count(&n)
	return n > 0
}

func jobMarkDone(jobID uint, activityID, status string) {
	_ = db().Save(&DBAutoReserveDone{JobID: jobID, ActivityID: activityID, Status: status}).Error
}

func jobIsDrySeen(jobID uint, activityID string) bool {
	var n int64
	db().Model(&DBAutoReserveDrySeen{}).Where("job_id = ? AND activity_id = ?", jobID, activityID).Count(&n)
	return n > 0
}

func jobMarkDrySeen(jobID uint, activityID string) {
	_ = db().Save(&DBAutoReserveDrySeen{JobID: jobID, ActivityID: activityID, Status: "dry"}).Error
}

func jobShouldSkip(jobID uint, activityID string, dryRun bool) bool {
	if jobIsDone(jobID, activityID) {
		return true
	}
	return dryRun && jobIsDrySeen(jobID, activityID)
}
