package main

import "time"

type DBSetting struct {
	Key   string `gorm:"primaryKey;size:128"`
	Value string `gorm:"type:text"`
}

func (DBSetting) TableName() string { return "settings" }

type DBMeta struct {
	Key       string    `gorm:"primaryKey;size:128"`
	Value     string    `gorm:"type:text"`
	UpdatedAt time.Time
}

func (DBMeta) TableName() string { return "meta" }

type DBAuthProfile struct {
	Name        string    `gorm:"primaryKey;size:128"`
	Note        string    `gorm:"type:text"`
	SourceJSON  string    `gorm:"column:source_json;type:text"`
	HeadersJSON string    `gorm:"column:headers_json;type:text"`
	CreatedAt   string    `gorm:"size:64"`
	UpdatedAt   time.Time
}

func (DBAuthProfile) TableName() string { return "auth_profiles" }

type DBSavedRequest struct {
	ID                   int       `gorm:"primaryKey"`
	File                 string    `gorm:"size:512"`
	CapturedAt           string    `gorm:"size:64"`
	Method               string    `gorm:"size:16"`
	URL                  string    `gorm:"type:text"`
	OriginalStatus       int
	Kind                 string    `gorm:"size:64"`
	Title                string    `gorm:"size:512"`
	Name                 string    `gorm:"size:512"`
	RecordJSON           string    `gorm:"column:record_json;type:text"`
	ResponseJSON         string    `gorm:"column:response_json;type:text"`
	OriginalResponseFile string    `gorm:"size:512"`
	SortOrder            int       `gorm:"index"`
	UpdatedAt            time.Time
}

func (DBSavedRequest) TableName() string { return "saved_requests" }

type DBRequestGroup struct {
	ID        string    `gorm:"primaryKey;size:64"`
	Name      string    `gorm:"size:256"`
	SortOrder int       `gorm:"index"`
	UpdatedAt time.Time
}

func (DBRequestGroup) TableName() string { return "request_groups" }

type DBRequestGroupItem struct {
	ID        uint   `gorm:"primaryKey;autoIncrement"`
	GroupID   string `gorm:"size:64;index;index:idx_group_pos,priority:1"`
	RequestID int    `gorm:"index"`
	Position  int    `gorm:"index:idx_group_pos,priority:2"`
}

func (DBRequestGroupItem) TableName() string { return "request_group_items" }

type DBParamEndpoint struct {
	ID          uint      `gorm:"primaryKey;autoIncrement"`
	PayloadJSON string    `gorm:"column:payload_json;type:text"`
	SortOrder   int
	UpdatedAt   time.Time
}

func (DBParamEndpoint) TableName() string { return "param_endpoints" }

type DBDeletedRequest struct {
	ID         int       `gorm:"primaryKey"`
	FileName   string    `gorm:"size:512"`
	RecordJSON string    `gorm:"column:record_json;type:text"`
	DeletedAt  time.Time
}

func (DBDeletedRequest) TableName() string { return "deleted_requests" }

type DBAutoReserveJob struct {
	ID                     uint      `gorm:"primaryKey;autoIncrement"`
	Name                   string    `gorm:"size:256"`
	AccountName            string    `gorm:"size:128;index"`
	Enabled                bool      `gorm:"index"`
	DryRun                 bool
	IntervalSeconds        int
	RegionPathJSON         string `gorm:"column:region_path_json;type:text"`
	RegionLabelsJSON       string `gorm:"column:region_labels_json;type:text"`
	ContactName            string `gorm:"size:128"`
	ParentIdentityListJSON string `gorm:"column:parent_identity_list_json;type:text"`
	SignatureImageName     string `gorm:"size:256"`
	SignatureImage         []byte `gorm:"type:blob"`
	ContactPhone           string `gorm:"size:64"`
	Address                string `gorm:"type:text"`
	District               string `gorm:"size:256"`
	ProvID                 string `gorm:"size:64"`
	CityID                 string `gorm:"size:64"`
	AreaID                 string `gorm:"size:64"`
	StreetID               string `gorm:"size:64"`
	UpcomingWindowHours    *int
	// 监控范围里的人员限制：nil 表示不限制
	LimitChildAge          *float64
	LimitBabyCount         *int
	LimitParentCount       *int
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

func (DBAutoReserveJob) TableName() string { return "auto_reserve_jobs" }

type DBAutoReserveJobOrg struct {
	ID      uint   `gorm:"primaryKey;autoIncrement"`
	JobID   uint   `gorm:"index;uniqueIndex:uid_job_org"`
	OrgID   string `gorm:"size:64;uniqueIndex:uid_job_org"`
	OrgName string `gorm:"size:512"`
}

func (DBAutoReserveJobOrg) TableName() string { return "auto_reserve_job_orgs" }

type DBAutoReserveLog struct {
	ID                 string    `gorm:"primaryKey;size:64"`
	JobID              uint      `gorm:"index"`
	At                 time.Time `gorm:"index"`
	AtText             string    `gorm:"size:64"`
	Level              string    `gorm:"size:32"`
	ActivityID         string    `gorm:"size:64;index"`
	ActivityName       string    `gorm:"size:512"`
	OrgID              string    `gorm:"size:64"`
	OrgName            string    `gorm:"size:512"`
	Waiting            bool
	DryRun             bool
	Message            string `gorm:"type:text"`
	PayloadSummaryJSON string `gorm:"column:payload_summary_json;type:text"`
}

func (DBAutoReserveLog) TableName() string { return "auto_reserve_logs" }

type DBAutoReserveDone struct {
	JobID      uint   `gorm:"primaryKey;autoIncrement:false"`
	ActivityID string `gorm:"primaryKey;size:64"`
	Status     string `gorm:"size:64"`
}

func (DBAutoReserveDone) TableName() string { return "auto_reserve_done" }

type DBAutoReserveDrySeen struct {
	JobID      uint   `gorm:"primaryKey;autoIncrement:false"`
	ActivityID string `gorm:"primaryKey;size:64"`
	Status     string `gorm:"size:64"`
}

func (DBAutoReserveDrySeen) TableName() string { return "auto_reserve_dry_seen" }

type DBAutoReserveActivity struct {
	JobID       uint      `gorm:"primaryKey;autoIncrement:false"`
	PayloadJSON string    `gorm:"column:payload_json;type:text"`
	UpdatedAt   time.Time
}

func (DBAutoReserveActivity) TableName() string { return "auto_reserve_activities" }
