package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const metaMigrationKey = "files_migrated_v1"

func migrateFilesToDBIfNeeded() error {
	gdb := db()
	if gdb == nil {
		return fmt.Errorf("db not initialized")
	}
	var meta DBMeta
	err := gdb.First(&meta, "key = ?", metaMigrationKey).Error
	if err == nil && meta.Value == "done" {
		log.Printf("migration: already done (%s)", metaMigrationKey)
		return nil
	}

	counts := map[string]int{}
	if err := migrateAuthProfiles(counts); err != nil {
		return fmt.Errorf("auth profiles: %w", err)
	}
	if err := migrateCurrentAuth(counts); err != nil {
		return fmt.Errorf("current auth: %w", err)
	}
	if err := migrateSavedRequests(counts); err != nil {
		return fmt.Errorf("saved requests: %w", err)
	}
	if err := migrateGroups(counts); err != nil {
		return fmt.Errorf("groups: %w", err)
	}
	if err := migrateParams(counts); err != nil {
		return fmt.Errorf("params: %w", err)
	}
	if err := migrateDeletedRecords(counts); err != nil {
		return fmt.Errorf("deleted: %w", err)
	}
	if err := migrateAutoReserve(counts); err != nil {
		return fmt.Errorf("auto-reserve: %w", err)
	}

	summary, _ := json.Marshal(counts)
	if err := gdb.Save(&DBMeta{Key: metaMigrationKey, Value: "done", UpdatedAt: time.Now()}).Error; err != nil {
		return err
	}
	_ = gdb.Save(&DBMeta{Key: "files_migrated_v1_counts", Value: string(summary), UpdatedAt: time.Now()}).Error
	log.Printf("migration: completed %s", string(summary))
	return nil
}

func migrateAuthProfiles(counts map[string]int) error {
	dir := filepath.Clean(filepath.Join(rootDir, "..", "auth-profile", "profiles"))
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return err
		}
		var raw map[string]any
		if err := json.Unmarshal(b, &raw); err != nil {
			return fmt.Errorf("%s: %w", e.Name(), err)
		}
		name, _ := raw["name"].(string)
		if name == "" {
			name = strings.TrimSuffix(e.Name(), ".json")
		}
		note, _ := raw["note"].(string)
		created, _ := raw["createdAt"].(string)
		headers, _ := raw["headers"].(map[string]any)
		hmap := map[string]string{}
		for k, v := range headers {
			hmap[k] = fmt.Sprint(v)
		}
		hj, _ := json.Marshal(hmap)
		sj, _ := json.Marshal(raw["source"])
		row := DBAuthProfile{
			Name:        name,
			Note:        note,
			SourceJSON:  string(sj),
			HeadersJSON: string(hj),
			CreatedAt:   created,
			UpdatedAt:   time.Now(),
		}
		if err := db().Save(&row).Error; err != nil {
			return err
		}
		n++
	}
	counts["auth_profiles"] = n
	return nil
}

func migrateCurrentAuth(counts map[string]int) error {
	b, err := os.ReadFile(filepath.Join(rootDir, "activity-auth.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var st map[string]any
	if err := json.Unmarshal(b, &st); err != nil {
		return err
	}
	cur, _ := st["current"].(string)
	if err := db().Save(&DBSetting{Key: "current_auth_profile", Value: cur}).Error; err != nil {
		return err
	}
	counts["current_auth"] = 1
	return nil
}

func migrateSavedRequests(counts map[string]int) error {
	b, err := os.ReadFile(filepath.Join(rootDir, "index.json"))
	if err != nil {
		if releaseBuild && os.IsNotExist(err) {
			// 发布版在没有 index.json 的目录首次启动：没有可导入的接口，建空库即可
			counts["savedRequests"] = 0
			return nil
		}
		return err
	}
	var idx IndexFile
	if err := json.Unmarshal(b, &idx); err != nil {
		return err
	}
	_ = db().Save(&DBSetting{Key: "index_appid", Value: idx.AppID}).Error
	_ = db().Save(&DBSetting{Key: "index_name", Value: idx.Name}).Error
	n := 0
	for i, item := range idx.Requests {
		recPath := filepath.Join(rootDir, item.File)
		recBytes, err := os.ReadFile(recPath)
		if err != nil {
			recBytes = []byte("{}")
		}
		var rec Record
		_ = json.Unmarshal(recBytes, &rec)
		resp := ""
		if rec.OriginalResponseFile != "" {
			if rb, err := os.ReadFile(filepath.Join(rootDir, rec.OriginalResponseFile)); err == nil {
				resp = string(rb)
			}
		} else {
			base := filepath.Base(item.File)
			if rb, err := os.ReadFile(filepath.Join(rootDir, "responses", base)); err == nil {
				resp = string(rb)
			}
		}
		row := DBSavedRequest{
			ID:                   item.ID,
			File:                 item.File,
			CapturedAt:           item.CapturedAt,
			Method:               item.Method,
			URL:                  item.URL,
			OriginalStatus:       item.OriginalStatus,
			Kind:                 item.Kind,
			Title:                item.Title,
			Name:                 rec.Name,
			RecordJSON:           string(recBytes),
			ResponseJSON:         resp,
			OriginalResponseFile: rec.OriginalResponseFile,
			SortOrder:            i,
			UpdatedAt:            time.Now(),
		}
		if err := db().Save(&row).Error; err != nil {
			return err
		}
		n++
	}
	counts["saved_requests"] = n
	return nil
}

func migrateGroups(counts map[string]int) error {
	b, err := os.ReadFile(filepath.Join(rootDir, "groups.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var wrap map[string]any
	if err := json.Unmarshal(b, &wrap); err != nil {
		return err
	}
	db().Where("1 = 1").Delete(&DBRequestGroupItem{})
	db().Where("1 = 1").Delete(&DBRequestGroup{})
	gn, in := 0, 0
	groups, _ := wrap["groups"].([]any)
	for gi, raw := range groups {
		g, _ := raw.(map[string]any)
		id, _ := g["id"].(string)
		name, _ := g["name"].(string)
		if err := db().Save(&DBRequestGroup{ID: id, Name: name, SortOrder: gi, UpdatedAt: time.Now()}).Error; err != nil {
			return err
		}
		gn++
		items, _ := g["items"].([]any)
		for pi, ridRaw := range items {
			rid := 0
			switch v := ridRaw.(type) {
			case float64:
				rid = int(v)
			}
			if err := db().Create(&DBRequestGroupItem{GroupID: id, RequestID: rid, Position: pi}).Error; err != nil {
				return err
			}
			in++
		}
	}
	ungrouped, _ := wrap["ungrouped"].([]any)
	for pi, ridRaw := range ungrouped {
		rid := 0
		switch v := ridRaw.(type) {
		case float64:
			rid = int(v)
		}
		if err := db().Create(&DBRequestGroupItem{GroupID: "", RequestID: rid, Position: pi}).Error; err != nil {
			return err
		}
		in++
	}
	counts["request_groups"] = gn
	counts["request_group_items"] = in
	return nil
}

func migrateParams(counts map[string]int) error {
	b, err := os.ReadFile(filepath.Join(rootDir, "params.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var wrap map[string]any
	if err := json.Unmarshal(b, &wrap); err != nil {
		return err
	}
	note, _ := wrap["note"].(string)
	_ = db().Save(&DBSetting{Key: "params_note", Value: note}).Error
	db().Where("1 = 1").Delete(&DBParamEndpoint{})
	n := 0
	eps, _ := wrap["endpoints"].([]any)
	for i, ep := range eps {
		pj, _ := json.Marshal(ep)
		if err := db().Create(&DBParamEndpoint{PayloadJSON: string(pj), SortOrder: i, UpdatedAt: time.Now()}).Error; err != nil {
			return err
		}
		n++
	}
	counts["param_endpoints"] = n
	return nil
}

func migrateDeletedRecords(counts map[string]int) error {
	dir := filepath.Join(rootDir, "deleted-records")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var rec map[string]any
		_ = json.Unmarshal(b, &rec)
		id := 0
		switch v := rec["id"].(type) {
		case float64:
			id = int(v)
		}
		if id == 0 {
			fmt.Sscanf(e.Name(), "%d", &id)
		}
		if id == 0 {
			id = 900000 + n
		}
		row := DBDeletedRequest{ID: id, FileName: e.Name(), RecordJSON: string(b), DeletedAt: time.Now()}
		_ = db().Save(&row).Error
		n++
	}
	counts["deleted_requests"] = n
	return nil
}

func migrateAutoReserve(counts map[string]int) error {
	cfgPath := filepath.Join(rootDir, "auto-reserve", "config.json")
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			counts["auto_reserve_jobs"] = 0
			return nil
		}
		return err
	}
	var cfg AutoReserveConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return err
	}
	account := ""
	var st DBSetting
	if db().First(&st, "key = ?", "current_auth_profile").Error == nil {
		account = st.Value
	}
	if account == "" {
		account = currentAuthProfileName()
	}
	if account == "" {
		account = "default"
	}

	var existing int64
	db().Model(&DBAutoReserveJob{}).Count(&existing)
	if existing > 0 {
		counts["auto_reserve_jobs"] = int(existing)
		counts["auto_reserve_skipped_legacy"] = 1
		var first DBAutoReserveJob
		if db().Order("id asc").First(&first).Error == nil {
			return migrateAutoReserveExtras(first.ID, counts)
		}
		return nil
	}

	regionPath, _ := json.Marshal(cfg.RegionPath)
	regionLabels, _ := json.Marshal(cfg.RegionLabels)
	idents, _ := json.Marshal(cfg.ParentIdentityList)
	var sig []byte
	sigName := cfg.SignatureImageName
	if sigName == "" {
		sigName = "signature.png"
	}
	sigPath := filepath.Join(rootDir, "auto-reserve", sigName)
	if sb, err := os.ReadFile(sigPath); err == nil {
		sig = sb
	}
	job := DBAutoReserveJob{
		Name:                   "默认任务",
		AccountName:            account,
		Enabled:                false,
		DryRun:                 true,
		IntervalSeconds:        cfg.IntervalSeconds,
		RegionPathJSON:         string(regionPath),
		RegionLabelsJSON:       string(regionLabels),
		ContactName:            cfg.ContactName,
		ParentIdentityListJSON: string(idents),
		SignatureImageName:     cfg.SignatureImageName,
		SignatureImage:         sig,
		ContactPhone:           cfg.ContactPhone,
		Address:                cfg.Address,
		District:               cfg.District,
		CreatedAt:              time.Now(),
		UpdatedAt:              time.Now(),
	}
	if cfg.DryRun {
		job.DryRun = true
	} else {
		// still keep dryRun true on migration for safety? User said keep dryRun behavior - preserve value
		job.DryRun = cfg.DryRun
	}
	if job.IntervalSeconds < 15 {
		job.IntervalSeconds = 60
	}
	if cfg.ProvID != nil {
		job.ProvID = formatStoredID(cfg.ProvID)
	}
	if cfg.CityID != nil {
		job.CityID = formatStoredID(cfg.CityID)
	}
	if cfg.AreaID != nil {
		job.AreaID = formatStoredID(cfg.AreaID)
	}
	if cfg.StreetID != nil {
		job.StreetID = formatStoredID(cfg.StreetID)
	}
	job.UpcomingWindowHours = cfg.UpcomingWindowHours
	if err := db().Create(&job).Error; err != nil {
		return err
	}
	for _, o := range cfg.Orgs {
		_ = db().Create(&DBAutoReserveJobOrg{JobID: job.ID, OrgID: o.OrgID, OrgName: o.OrgName}).Error
	}
	counts["auto_reserve_jobs"] = 1
	counts["auto_reserve_orgs"] = len(cfg.Orgs)
	return migrateAutoReserveExtras(job.ID, counts)
}

func migrateAutoReserveExtras(jobID uint, counts map[string]int) error {
	if jobID == 0 {
		return nil
	}
	lb, err := os.ReadFile(filepath.Join(rootDir, "auto-reserve", "logs.json"))
	if err == nil {
		var wrap map[string]any
		if json.Unmarshal(lb, &wrap) == nil {
			logs, _ := wrap["logs"].([]any)
			ln := 0
			for _, raw := range logs {
				e, _ := raw.(map[string]any)
				atText, _ := e["at"].(string)
				at := time.Now()
				if t, err := time.ParseInLocation("2006-01-02 15:04:05", atText, time.Local); err == nil {
					at = t
				}
				ps, _ := json.Marshal(e["payloadSummary"])
				id, _ := e["id"].(string)
				if id == "" {
					id = fmt.Sprintf("%d-%d", jobID, at.UnixNano())
				}
				level, _ := e["level"].(string)
				msg, _ := e["message"].(string)
				aid, _ := e["activityId"].(string)
				an, _ := e["activityName"].(string)
				oid, _ := e["orgId"].(string)
				on, _ := e["orgName"].(string)
				waiting, _ := e["waiting"].(bool)
				dry, _ := e["dryRun"].(bool)
				row := DBAutoReserveLog{
					ID: id, JobID: jobID, At: at, AtText: atText, Level: level,
					ActivityID: aid, ActivityName: an, OrgID: oid, OrgName: on,
					Waiting: waiting, DryRun: dry, Message: msg, PayloadSummaryJSON: string(ps),
				}
				if db().Save(&row).Error == nil {
					ln++
				}
			}
			counts["auto_reserve_logs"] = ln
			done, _ := wrap["done"].(map[string]any)
			for aid, st := range done {
				_ = db().Save(&DBAutoReserveDone{JobID: jobID, ActivityID: aid, Status: fmt.Sprint(st)}).Error
			}
			counts["auto_reserve_done"] = len(done)
			drySeen, _ := wrap["drySeen"].(map[string]any)
			for aid, st := range drySeen {
				_ = db().Save(&DBAutoReserveDrySeen{JobID: jobID, ActivityID: aid, Status: fmt.Sprint(st)}).Error
			}
			counts["auto_reserve_dry_seen"] = len(drySeen)
		}
	}
	ab, err := os.ReadFile(filepath.Join(rootDir, "auto-reserve", "activities.json"))
	if err == nil {
		_ = db().Save(&DBAutoReserveActivity{JobID: jobID, PayloadJSON: string(ab), UpdatedAt: time.Now()}).Error
		counts["auto_reserve_activities"] = 1
	}
	return nil
}
