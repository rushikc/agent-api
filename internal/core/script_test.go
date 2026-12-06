package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rushikesh/devhub/internal/config"
	"github.com/rushikesh/devhub/internal/registry"
	"github.com/rushikesh/devhub/internal/tmux"
)

func TestSaveScriptReplacesCommand(t *testing.T) {
	svc, _ := testService(t)
	dir := t.TempDir()
	svc.Cfg.WithDir(dir)
	cwd := t.TempDir()
	if err := svc.SaveScript("local-api", "python3 test.py", cwd); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveScript("local-api", "./bash.sh", cwd); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveScript("has space", "echo hi", cwd); err == nil {
		t.Fatal("expected invalid name")
	}
	if err := svc.SaveScript("ok", "   ", cwd); err == nil {
		t.Fatal("expected empty command")
	}
	got, err := os.ReadFile(filepath.Join(dir, config.ConfigName))
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	if !strings.Contains(text, "./bash.sh") || strings.Contains(text, "python3 test.py") {
		t.Fatalf("config:\n%s", text)
	}
	if svc.Cfg.Scripts["local-api"].Project != "krayon" {
		t.Fatalf("project %q", svc.Cfg.Scripts["local-api"].Project)
	}
}

func TestRunScriptTypesCommandThenAttaches(t *testing.T) {
	svc, fake := testService(t)
	cwd := svc.Cfg.Projects["krayon"]
	svc.Cfg.Scripts = map[string]config.Script{
		"local-api": {Command: "python3 test.py", Cwd: cwd, Project: "krayon"},
	}
	if err := svc.RunScript("local-api"); err != nil {
		t.Fatal(err)
	}
	if !sawLiteral(fake.Calls, "python3 test.py") || !sawEnter(fake.Calls) || !sawSwitch(fake.Calls) {
		t.Fatalf("calls %+v", fake.Calls)
	}
	if !sawWindow(fake.Calls, "local-api") {
		t.Fatalf("window missing: %+v", fake.Calls)
	}
	row, err := svc.DB.GetByProjectName("krayon", "local-api")
	if err != nil {
		t.Fatal(err)
	}
	if row.Kind != registry.KindActive || row.Status != registry.StatusRunning {
		t.Fatalf("%s %s", row.Kind, row.Status)
	}

	fake.Calls = nil
	if err := svc.RunScript("local-api"); err != nil {
		t.Fatal(err)
	}
	if sawLiteral(fake.Calls, "python3 test.py") || sawEnter(fake.Calls) {
		t.Fatalf("second run typed the command: %+v", fake.Calls)
	}
	if !sawSwitch(fake.Calls) {
		t.Fatalf("second run did not attach: %+v", fake.Calls)
	}
}

func sawLiteral(calls []tmux.Call, text string) bool {
	for _, c := range calls {
		if c.Op == "send-keys" && len(c.Command) == 2 && c.Command[0] == "-l" && c.Command[1] == text {
			return true
		}
	}
	return false
}

func sawEnter(calls []tmux.Call) bool {
	for _, c := range calls {
		if c.Op == "send-keys" && len(c.Command) == 1 && c.Command[0] == "Enter" {
			return true
		}
	}
	return false
}

func sawSwitch(calls []tmux.Call) bool {
	for _, c := range calls {
		if c.Op == "switch-client" {
			return true
		}
	}
	return false
}

func sawWindow(calls []tmux.Call, name string) bool {
	for _, c := range calls {
		if (c.Op == "new-session" || c.Op == "new-window") && c.Window == name {
			return true
		}
	}
	return false
}
