package tmux

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestGroupedViewsIndependentWindows(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	sock := fmt.Sprintf("devhub-viewtest-%d", os.Getpid())
	tm := func(args ...string) (string, error) {
		out, err := exec.Command("tmux", append([]string{"-L", sock, "-f", "/dev/null"}, args...)...).CombinedOutput()
		return string(out), err
	}
	t.Cleanup(func() { _, _ = tm("kill-server") })
	if out, err := tm("new-session", "-d", "-s", "dh-doc-mate", "-n", "v1", "-x", "80", "-y", "24"); err != nil {
		t.Fatalf("base: %v %s", err, out)
	}
	if out, err := tm("new-window", "-t", "dh-doc-mate", "-n", "v2"); err != nil {
		t.Fatalf("window: %v %s", err, out)
	}
	idsOut, err := tm("list-windows", "-t", "dh-doc-mate", "-F", "#{window_id} #{window_name}")
	if err != nil {
		t.Fatalf("list-windows: %v %s", err, idsOut)
	}
	var id1, id2 string
	for _, line := range strings.Split(strings.TrimSpace(idsOut), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		switch parts[1] {
		case "v1":
			id1 = parts[0]
		case "v2":
			id2 = parts[0]
		}
	}
	if id1 == "" || id2 == "" || id1 == id2 {
		t.Fatalf("window ids %q %q from %s", id1, id2, idsOut)
	}
	if out, err := tm("new-session", "-d", "-t", "dh-doc-mate", "-s", "dh-doc-mate~A"); err != nil {
		t.Fatalf("view A: %v %s", err, out)
	}
	if out, err := tm("new-session", "-d", "-t", "dh-doc-mate", "-s", "dh-doc-mate~B"); err != nil {
		t.Fatalf("view B: %v %s", err, out)
	}
	if out, err := tm("select-window", "-t", "dh-doc-mate~A:"+id1); err != nil {
		t.Fatalf("select A: %v %s", err, out)
	}
	if out, err := tm("select-window", "-t", "dh-doc-mate~B:"+id2); err != nil {
		t.Fatalf("select B: %v %s", err, out)
	}
	time.Sleep(time.Second)
	curA, err := tm("display-message", "-t", "dh-doc-mate~A", "-p", "#{window_id}")
	if err != nil {
		t.Fatalf("cur A: %v %s", err, curA)
	}
	curB, err := tm("display-message", "-t", "dh-doc-mate~B", "-p", "#{window_id}")
	if err != nil {
		t.Fatalf("cur B: %v %s", err, curB)
	}
	if strings.TrimSpace(curA) != id1 || strings.TrimSpace(curB) != id2 {
		t.Fatalf("independent windows: A=%q want %s; B=%q want %s", curA, id1, curB, id2)
	}
	listA, err := tm("list-windows", "-t", "dh-doc-mate~A", "-F", "#{window_name}")
	if err != nil {
		t.Fatal(err)
	}
	listB, err := tm("list-windows", "-t", "dh-doc-mate~B", "-F", "#{window_name}")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(listA) != strings.TrimSpace(listB) {
		t.Fatalf("window lists differ:\nA=%q\nB=%q", listA, listB)
	}
	if !strings.Contains(listA, "v1") || !strings.Contains(listA, "v2") {
		t.Fatalf("shared list %q", listA)
	}
}
