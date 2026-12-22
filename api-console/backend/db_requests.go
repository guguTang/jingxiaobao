package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func loadIndex() (*IndexFile, error) {
	if db() == nil {
		return loadIndexFromFile()
	}
	var rows []DBSavedRequest
	if err := db().Order("sort_order asc, id asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	var appid, name string
	var s DBSetting
	if db().First(&s, "key = ?", "index_appid").Error == nil {
		appid = s.Value
	}
	if db().First(&s, "key = ?", "index_name").Error == nil {
		name = s.Value
	}
	idx := &IndexFile{AppID: appid, Name: name, Count: len(rows)}
	for _, r := range rows {
		idx.Requests = append(idx.Requests, IndexItem{
			ID: r.ID, File: r.File, CapturedAt: r.CapturedAt, Method: r.Method,
			URL: r.URL, OriginalStatus: r.OriginalStatus, Kind: r.Kind, Title: r.Title,
		})
	}
	return idx, nil
}

func loadIndexFromFile() (*IndexFile, error) {
	b, err := os.ReadFile(filepath.Join(rootDir, "index.json"))
	if err != nil {
		return nil, err
	}
	var idx IndexFile
	if err := json.Unmarshal(b, &idx); err != nil {
		return nil, err
	}
	return &idx, nil
}

func findItem(id int) (*IndexItem, error) {
	if db() != nil {
		var row DBSavedRequest
		if err := db().First(&row, "id = ?", id).Error; err != nil {
			return nil, nil
		}
		it := IndexItem{
			ID: row.ID, File: row.File, CapturedAt: row.CapturedAt, Method: row.Method,
			URL: row.URL, OriginalStatus: row.OriginalStatus, Kind: row.Kind, Title: row.Title,
		}
		return &it, nil
	}
	idx, err := loadIndexFromFile()
	if err != nil {
		return nil, err
	}
	for i := range idx.Requests {
		if idx.Requests[i].ID == id {
			return &idx.Requests[i], nil
		}
	}
	return nil, nil
}

func loadRecord(item *IndexItem) (*Record, error) {
	if item == nil {
		return nil, fmt.Errorf("nil item")
	}
	if db() != nil {
		var row DBSavedRequest
		if err := db().First(&row, "id = ?", item.ID).Error; err == nil && row.RecordJSON != "" {
			var rec Record
			if err := json.Unmarshal([]byte(row.RecordJSON), &rec); err != nil {
				return nil, err
			}
			return &rec, nil
		}
	}
	b, err := os.ReadFile(filepath.Join(rootDir, item.File))
	if err != nil {
		return nil, err
	}
	var rec Record
	if err := json.Unmarshal(b, &rec); err != nil {
		return nil, err
	}
	return &rec, nil
}

func dbUpsertSavedRequest(item IndexItem, rec *Record, recordJSON string) error {
	if db() == nil {
		return nil
	}
	name := ""
	orf := ""
	if rec != nil {
		name = rec.Name
		orf = rec.OriginalResponseFile
	}
	var sortOrder int
	var existing DBSavedRequest
	if db().First(&existing, "id = ?", item.ID).Error == nil {
		sortOrder = existing.SortOrder
	} else {
		var max int
		db().Model(&DBSavedRequest{}).Select("COALESCE(MAX(sort_order), -1)").Scan(&max)
		sortOrder = max + 1
	}
	row := DBSavedRequest{
		ID: item.ID, File: item.File, CapturedAt: item.CapturedAt, Method: item.Method,
		URL: item.URL, OriginalStatus: item.OriginalStatus, Kind: item.Kind, Title: item.Title,
		Name: name, RecordJSON: recordJSON, OriginalResponseFile: orf, SortOrder: sortOrder,
		UpdatedAt: time.Now(),
	}
	if existing.ID != 0 {
		row.ResponseJSON = existing.ResponseJSON
	}
	return db().Save(&row).Error
}

func dbDeleteSavedRequest(id int) error {
	if db() == nil {
		return nil
	}
	db().Where("request_id = ?", id).Delete(&DBRequestGroupItem{})
	return db().Delete(&DBSavedRequest{}, "id = ?", id).Error
}

func dbArchiveDeletedRequest(id int, fileName, recordJSON string) error {
	if db() == nil {
		return nil
	}
	return db().Save(&DBDeletedRequest{ID: id, FileName: fileName, RecordJSON: recordJSON, DeletedAt: time.Now()}).Error
}
