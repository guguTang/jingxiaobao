package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

func syncSavedRequestFromDisk(id int) {
	if db() == nil {
		return
	}
	item, err := findItem(id)
	if err != nil || item == nil {
		// try load from index file as fallback
		idx, err := loadIndexFromFile()
		if err != nil {
			return
		}
		for i := range idx.Requests {
			if idx.Requests[i].ID == id {
				item = &idx.Requests[i]
				break
			}
		}
	}
	if item == nil {
		return
	}
	b, err := os.ReadFile(filepath.Join(rootDir, item.File))
	if err != nil {
		return
	}
	var rec Record
	_ = json.Unmarshal(b, &rec)
	_ = dbUpsertSavedRequest(*item, &rec, string(b))
}
