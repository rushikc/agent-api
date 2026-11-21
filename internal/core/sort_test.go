package core

import (
	"testing"

	"github.com/rushikesh/devhub/internal/registry"
)

func TestSortSessionsCurrentFirstThenRecency(t *testing.T) {
	items := []SessionView{
		{Session: registry.Session{Project: "a", Name: "old", TmuxTarget: "dh-a:@1", LastUsedAt: 10}},
		{Session: registry.Session{Project: "b", Name: "mid", TmuxTarget: "dh-b:@2", LastUsedAt: 20}},
		{Session: registry.Session{Project: "c", Name: "new", TmuxTarget: "dh-c:@3", LastUsedAt: 30}},
	}
	SortSessions(items, "")
	if items[0].Session.Name != "new" || items[2].Session.Name != "old" {
		t.Fatalf("recency %s %s %s", items[0].Session.Name, items[1].Session.Name, items[2].Session.Name)
	}
	SortSessions(items, "dh-a:@1")
	if items[0].Session.Name != "old" {
		t.Fatalf("current first %s", items[0].Session.Name)
	}
	if items[1].Session.Name != "new" {
		t.Fatalf("rest recency %s", items[1].Session.Name)
	}
}
