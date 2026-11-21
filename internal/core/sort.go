package core

import (
	"sort"

	"github.com/rushikesh/devhub/internal/registry"
)

// SortSessions puts currentTarget first (when set), then last_used_at descending.
func SortSessions(items []SessionView, currentTarget string) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i].Session, items[j].Session
		if currentTarget != "" {
			am := registry.MatchTmuxTarget(a, currentTarget)
			bm := registry.MatchTmuxTarget(b, currentTarget)
			if am != bm {
				return am
			}
		}
		if a.LastUsedAt != b.LastUsedAt {
			return a.LastUsedAt > b.LastUsedAt
		}
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.Name < b.Name
	})
}
