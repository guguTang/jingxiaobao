package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type groupsFile struct {
	Groups    []groupDef `json:"groups"`
	Ungrouped []int      `json:"ungrouped"`
}

type groupDef struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Items []int  `json:"items"`
}

func loadGroupsFile() (*groupsFile, error) {
	if db() != nil {
		return loadGroupsFromDB()
	}
	return loadGroupsFromDisk()
}

func loadGroupsFromDisk() (*groupsFile, error) {
	b, err := os.ReadFile(filepath.Join(rootDir, "groups.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return &groupsFile{Groups: []groupDef{}, Ungrouped: []int{}}, nil
		}
		return nil, err
	}
	var g groupsFile
	if err := json.Unmarshal(b, &g); err != nil {
		return nil, err
	}
	if g.Groups == nil {
		g.Groups = []groupDef{}
	}
	if g.Ungrouped == nil {
		g.Ungrouped = []int{}
	}
	return &g, nil
}

func loadGroupsFromDB() (*groupsFile, error) {
	var groups []DBRequestGroup
	if err := db().Order("sort_order asc").Find(&groups).Error; err != nil {
		return nil, err
	}
	out := &groupsFile{Groups: []groupDef{}, Ungrouped: []int{}}
	for _, g := range groups {
		var items []DBRequestGroupItem
		db().Where("group_id = ?", g.ID).Order("position asc").Find(&items)
		ids := make([]int, 0, len(items))
		for _, it := range items {
			ids = append(ids, it.RequestID)
		}
		out.Groups = append(out.Groups, groupDef{ID: g.ID, Name: g.Name, Items: ids})
	}
	var ungrouped []DBRequestGroupItem
	db().Where("group_id = ?", "").Order("position asc").Find(&ungrouped)
	for _, it := range ungrouped {
		out.Ungrouped = append(out.Ungrouped, it.RequestID)
	}
	return out, nil
}

func saveGroupsFile(g *groupsFile) error {
	if db() != nil {
		if err := saveGroupsToDB(g); err != nil {
			return err
		}
	}
	b, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, 10)
	return os.WriteFile(filepath.Join(rootDir, "groups.json"), b, 0o644)
}

func saveGroupsToDB(g *groupsFile) error {
	tx := db().Begin()
	if err := tx.Where("1 = 1").Delete(&DBRequestGroupItem{}).Error; err != nil {
		tx.Rollback()
		return err
	}
	if err := tx.Where("1 = 1").Delete(&DBRequestGroup{}).Error; err != nil {
		tx.Rollback()
		return err
	}
	for gi, grp := range g.Groups {
		if err := tx.Save(&DBRequestGroup{ID: grp.ID, Name: grp.Name, SortOrder: gi, UpdatedAt: time.Now()}).Error; err != nil {
			tx.Rollback()
			return err
		}
		for pi, rid := range grp.Items {
			if err := tx.Create(&DBRequestGroupItem{GroupID: grp.ID, RequestID: rid, Position: pi}).Error; err != nil {
				tx.Rollback()
				return err
			}
		}
	}
	for pi, rid := range g.Ungrouped {
		if err := tx.Create(&DBRequestGroupItem{GroupID: "", RequestID: rid, Position: pi}).Error; err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit().Error
}
