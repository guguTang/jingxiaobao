package main

import "os"

func lookupEnv(k string) string { return os.Getenv(k) }

// listAuthProfileSummaries 供自动预约账号下拉；优先 DB。
func listAuthProfileSummaries() []authProfileSummary {
	var rows []DBAuthProfile
	if db() != nil {
		db().Order("name asc").Find(&rows)
		out := make([]authProfileSummary, 0, len(rows))
		for _, r := range rows {
			out = append(out, authProfileSummary{Name: r.Name, Note: r.Note})
		}
		if len(out) > 0 {
			return out
		}
	}
	// fallback: reuse existing list from auth_profile if available via files
	return nil
}
