package main

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
)

// 接口分组与排序只存在 groups.json 里，不改 index.json 和 records。

type GroupDef struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Items []int  `json:"items"`
}

type GroupLayout struct {
	Groups    []GroupDef `json:"groups"`
	Ungrouped []int      `json:"ungrouped"`
}

func groupsPath() string { return filepath.Join(rootDir, "groups.json") }

func readGroups() GroupLayout {
	layout := GroupLayout{Groups: []GroupDef{}, Ungrouped: []int{}}
	g, err := loadGroupsFile()
	if err != nil || g == nil {
		return layout
	}
	for _, x := range g.Groups {
		layout.Groups = append(layout.Groups, GroupDef{ID: x.ID, Name: x.Name, Items: x.Items})
	}
	layout.Ungrouped = append([]int{}, g.Ungrouped...)
	return layout
}

func currentRequestIDs() (map[int]bool, []int) {
	set := map[int]bool{}
	order := []int{}
	idx, err := loadIndex()
	if err != nil || idx == nil {
		return set, order
	}
	for _, item := range idx.Requests {
		if item.ID > 0 && !set[item.ID] {
			set[item.ID] = true
			order = append(order, item.ID)
		}
	}
	return set, order
}

// 去掉已删除的接口和重复项，新出现的接口追加到未分组末尾。
func normalizeGroups(layout GroupLayout) GroupLayout {
	exists, order := currentRequestIDs()
	seen := map[int]bool{}
	out := GroupLayout{Groups: []GroupDef{}, Ungrouped: []int{}}
	usedGroup := map[string]bool{}
	for _, g := range layout.Groups {
		id := strings.TrimSpace(g.ID)
		if id == "" || usedGroup[id] {
			continue
		}
		usedGroup[id] = true
		items := []int{}
		for _, it := range g.Items {
			if exists[it] && !seen[it] {
				seen[it] = true
				items = append(items, it)
			}
		}
		out.Groups = append(out.Groups, GroupDef{ID: id, Name: strings.TrimSpace(g.Name), Items: items})
	}
	for _, it := range layout.Ungrouped {
		if exists[it] && !seen[it] {
			seen[it] = true
			out.Ungrouped = append(out.Ungrouped, it)
		}
	}
	for _, it := range order {
		if !seen[it] {
			seen[it] = true
			out.Ungrouped = append(out.Ungrouped, it)
		}
	}
	return out
}

func handleGroups(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, 200, normalizeGroups(readGroups()))
	case http.MethodPut:
		raw, err := io.ReadAll(io.LimitReader(r.Body, 1_000_000))
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": "读取失败"})
			return
		}
		var layout GroupLayout
		if err := json.Unmarshal(raw, &layout); err != nil {
			writeJSON(w, 400, map[string]any{"error": "分组数据格式不对"})
			return
		}
		for _, g := range layout.Groups {
			if strings.TrimSpace(g.Name) == "" {
				writeJSON(w, 400, map[string]any{"error": "分组名称不能为空"})
				return
			}
		}
		next := normalizeGroups(layout)
		if err := persistGroupLayout(next); err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, 200, next)
	default:
		writeJSON(w, 405, map[string]any{"error": "方法不允许"})
	}
}


func persistGroupLayout(layout GroupLayout) error {
	g := &groupsFile{Groups: []groupDef{}, Ungrouped: append([]int{}, layout.Ungrouped...)}
	for _, x := range layout.Groups {
		g.Groups = append(g.Groups, groupDef{ID: x.ID, Name: x.Name, Items: x.Items})
	}
	return saveGroupsFile(g)
}
