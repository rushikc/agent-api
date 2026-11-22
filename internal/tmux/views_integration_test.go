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

func TestEphemeralSessionArmedAfterAttach(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	sock := fmt.Sprintf("devhub-eph-%d", os.Getpid())
	t.Setenv("DEVHUB_TMUX_SOCKET", sock)
	cli := New()
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-L", sock, "kill-server").Run()
	})
	dir := t.TempDir()
	name := "dh-main~eph"
	if err := cli.NewSession(SessionOpts{
		Name:              name,
		Window:            MainWindow,
		Cwd:               dir,
		DestroyUnattached: true,
	}); err != nil {
		t.Fatal(err)
	}
	has, err := cli.HasSession(name)
	if err != nil || !has {
		t.Fatalf("session should exist before attach: has=%v err=%v", has, err)
	}
	flag, err := cli.ShowUserOption(name, EphemeralFlag)
	if err != nil || flag != "1" {
		t.Fatalf("@dh_ephemeral=%q err=%v", flag, err)
	}
	du := showSessionOption(t, sock, name, "destroy-unattached")
	if du == "on" {
		t.Fatal("destroy-unattached must not be set before attach")
	}

	cmd := exec.Command("tmux", "-L", sock, "-f", "/dev/null", "-C", "attach-session", "-t", name)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = stdin.Write([]byte("detach-client\n"))
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	var clients []string
	for i := 0; i < 50; i++ {
		clients, err = cli.ListClients()
		if err == nil && len(clients) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(clients) == 0 {
		t.Fatalf("control client never attached: %v", err)
	}

	t.Setenv("TMUX", "1")
	if err := cli.SwitchClient(name, clients[0]); err != nil {
		t.Fatalf("SwitchClient: %v", err)
	}
	du = showSessionOption(t, sock, name, "destroy-unattached")
	if du != "on" {
		t.Fatalf("destroy-unattached after attach: %q", du)
	}

	if _, err := stdin.Write([]byte("detach-client\n")); err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close()

	gone := false
	for i := 0; i < 50; i++ {
		has, err = cli.HasSession(name)
		if err == nil && !has {
			gone = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !gone {
		t.Fatal("ephemeral session should be destroyed after last client detaches")
	}
}

func showSessionOption(t *testing.T, sock, target, key string) string {
	t.Helper()
	out, err := exec.Command("tmux", "-L", sock, "show-options", "-t", target, "-qv", key).CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(out))
	}
	return strings.TrimSpace(string(out))
}
