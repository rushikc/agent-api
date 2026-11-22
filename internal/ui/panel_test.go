package ui

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/rushikesh/devhub/internal/config"
	"github.com/rushikesh/devhub/internal/core"
	"github.com/rushikesh/devhub/internal/monitor"
	"github.com/rushikesh/devhub/internal/registry"
	"github.com/rushikesh/devhub/internal/tmux"
)

var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(s string) string {
	return ansiEscape.ReplaceAllString(s, "")
}

type blockingChild struct{}

func (blockingChild) Init() tea.Cmd { return nil }
func (blockingChild) View() string  { return "child" }
func (blockingChild) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	return blockingChild{}, func() tea.Msg {
		time.Sleep(2 * time.Second)
		return nil
	}
}

func testPanel(t *testing.T) (panelModel, *core.Service, *tmux.Fake) {
	t.Helper()
	db, err := registry.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	fake := tmux.NewFake()
	cfg := config.Default().WithDir(t.TempDir())
	proj := t.TempDir()
	cfg.Projects = map[string]string{"doc-mate": proj, "other": t.TempDir()}
	svc := &core.Service{Cfg: cfg, Tmux: fake, DB: db, Sampler: monitor.NewSampler(nil)}
	m, err := newPanel(svc, "")
	if err != nil {
		t.Fatal(err)
	}
	return m, svc, fake
}

func applyKey(m panelModel, msg tea.KeyMsg) (panelModel, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(panelModel), cmd
}

func TestPanelEnterProjectCreatesNewSession(t *testing.T) {
	m, svc, fake := testPanel(t)
	if _, err := svc.NewActive("doc-mate", ""); err != nil {
		t.Fatal(err)
	}
	if err := m.reloadSessions(); err != nil {
		t.Fatal(err)
	}
	m.tab = panelTabProjects
	m.cursor = 0
	for i, n := range m.pFiltered {
		if n == "doc-mate" {
			m.cursor = i
		}
	}
	before := len(fake.Calls)
	m, cmd := applyKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("expected tea.Quit")
	}
	var createdV2, switched bool
	for _, c := range fake.Calls[before:] {
		if c.Op == "new-session" && c.Target != "" {
			continue
		}
		if (c.Op == "new-session" || c.Op == "new-window") && c.Window == "v2" {
			createdV2 = true
		}
		if (c.Op == "new-session" || c.Op == "new-window") && c.Window == "v1" {
			t.Fatalf("should not recreate v1: %+v", fake.Calls[before:])
		}
		if c.Op == "switch-client" {
			switched = true
		}
	}
	if !createdV2 {
		t.Fatalf("expected v2 create: %+v", fake.Calls[before:])
	}
	if !switched {
		t.Fatal("expected attach")
	}
	if _, err := svc.DB.GetByProjectName("doc-mate", "v2"); err != nil {
		t.Fatal(err)
	}
}

func TestPanelEnterSessionAttaches(t *testing.T) {
	m, svc, fake := testPanel(t)
	if _, err := svc.NewActive("doc-mate", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.NewActive("doc-mate", ""); err != nil {
		t.Fatal(err)
	}
	if err := m.reloadSessions(); err != nil {
		t.Fatal(err)
	}
	m.tab = panelTabSessions
	m.cursor = 0
	beforeNew := 0
	for _, c := range fake.Calls {
		if c.Op == "new-session" || c.Op == "new-window" {
			beforeNew++
		}
	}
	m, cmd := applyKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("expected tea.Quit")
	}
	afterNew := 0
	switched := false
	for _, c := range fake.Calls {
		if c.Op == "new-session" && c.Target != "" {
			continue
		}
		if c.Op == "new-session" || c.Op == "new-window" {
			afterNew++
		}
		if c.Op == "switch-client" {
			switched = true
		}
	}
	if afterNew != beforeNew {
		t.Fatalf("attach should not create: before %d after %d", beforeNew, afterNew)
	}
	if !switched {
		t.Fatal("expected switch-client")
	}
}

func TestPanelProjectCountRender(t *testing.T) {
	m, svc, _ := testPanel(t)
	if _, err := svc.NewActive("doc-mate", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.NewActive("doc-mate", ""); err != nil {
		t.Fatal(err)
	}
	if err := m.reloadSessions(); err != nil {
		t.Fatal(err)
	}
	m.tab = panelTabProjects
	view := stripANSI(m.View())
	if !regexp.MustCompile(`doc-mate\s+\(2\)`).MatchString(view) {
		t.Fatalf("missing count in %q", view)
	}
	if !strings.Contains(view, "other") || !strings.Contains(view, "(0)") {
		t.Fatalf("missing zero count in %q", view)
	}
}

func TestPanelArrowsCycleTabs(t *testing.T) {
	m, _, _ := testPanel(t)
	m.filter = "keep"
	m.cursor = 2
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.tab != panelTabProjects || m.cursor != 0 || m.filter != "" {
		t.Fatalf("right %+v cursor=%d filter=%q", m.tab, m.cursor, m.filter)
	}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.tab != panelTabScan {
		t.Fatalf("tab %d", m.tab)
	}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.tab != panelTabActions {
		t.Fatalf("tab %d", m.tab)
	}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.tab != panelTabSessions {
		t.Fatalf("wrap right tab %d", m.tab)
	}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyLeft})
	if m.tab != panelTabActions {
		t.Fatalf("wrap left tab %d", m.tab)
	}
}

func TestPanelArrowsIgnoredWhenChildOrConfirm(t *testing.T) {
	m, _, _ := testPanel(t)
	m.tab = panelTabSessions
	m.child = janitorModel{svc: m.svc}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRight})
	if m.tab != panelTabSessions {
		t.Fatalf("child stole panel tab: %d", m.tab)
	}
	m.child = nil
	m.confirm = "session:doc-mate/v1"
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyLeft})
	if m.tab != panelTabSessions || m.confirm == "" {
		t.Fatalf("confirm should keep tab: tab=%d confirm=%q", m.tab, m.confirm)
	}
}

func TestPanelTypedLettersFilter(t *testing.T) {
	m, _, _ := testPanel(t)
	m.tab = panelTabProjects
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
	if m.filter != "p" || m.tab != panelTabProjects {
		t.Fatalf("filter %q tab %d", m.filter, m.tab)
	}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	if m.filter != "ph" || m.tab != panelTabProjects {
		t.Fatalf("h should type when filter set: %q tab %d", m.filter, m.tab)
	}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	if m.filter != "phl" || m.tab != panelTabProjects {
		t.Fatalf("l should type when filter set: %q tab %d", m.filter, m.tab)
	}
}

func TestPanelHLSwitchWhenFilterEmpty(t *testing.T) {
	m, _, _ := testPanel(t)
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	if m.tab != panelTabProjects {
		t.Fatalf("l with empty filter: %d", m.tab)
	}
	m, _ = applyKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	if m.tab != panelTabSessions {
		t.Fatalf("h with empty filter: %d", m.tab)
	}
}

func TestPanelChildUpdateDoesNotRunTick(t *testing.T) {
	m, svc, _ := testPanel(t)
	tp := newTop(svc, true)
	m.child = tp
	start := time.Now()
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if time.Since(start) > 50*time.Millisecond {
		t.Fatalf("top child key blocked for %s", time.Since(start))
	}
	_ = cmd
	m.child = blockingChild{}
	start = time.Now()
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if time.Since(start) > 50*time.Millisecond {
		t.Fatalf("Update executed blocking cmd: %s", time.Since(start))
	}
	if cmd == nil {
		t.Fatal("expected child cmd to be returned")
	}
}

func TestPanelEmbeddedChildQReturnsToPanel(t *testing.T) {
	m, svc, _ := testPanel(t)
	m.child = newTop(svc, true)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	m = next.(panelModel)
	if cmd == nil {
		t.Fatal("expected close cmd")
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); ok {
		t.Fatal("embedded q should not quit")
	}
	next, _ = m.Update(msg)
	m = next.(panelModel)
	if m.child != nil {
		t.Fatal("expected return to panel")
	}
}

func TestPanelSessionPortsRender(t *testing.T) {
	m, svc, _ := testPanel(t)
	if _, err := svc.NewActive("doc-mate", "v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.NewActive("doc-mate", "web"); err != nil {
		t.Fatal(err)
	}
	if err := m.reloadSessions(); err != nil {
		t.Fatal(err)
	}
	m.width = 120
	m.tab = panelTabSessions
	m.ports = map[string][]int{
		"doc-mate/v1": {3000, 4000, 4400, 5000, 5001, 5002, 5003, 5004, 5005, 5006, 5007},
	}
	view := stripANSI(m.View())
	if !strings.Contains(view, ":3000 :4000 :4400 +8") {
		t.Fatalf("missing capped ports in %q", view)
	}
	if !strings.Contains(view, "doc-mate/web") {
		t.Fatalf("missing web session in %q", view)
	}
	webLine := ""
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "doc-mate/web") {
			webLine = line
			break
		}
	}
	if webLine == "" {
		t.Fatal("web line")
	}
	if strings.Contains(webLine, ":3000") || strings.Contains(webLine, ":4000") || strings.Contains(webLine, ":4400") {
		t.Fatalf("web should have empty ports: %q", webLine)
	}
}

func TestPanelSessionColumnsAlign(t *testing.T) {
	m, svc, _ := testPanel(t)
	if _, err := svc.NewActive("doc-mate", "v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.NewActive("doc-mate", "web"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.NewActive("other", "api"); err != nil {
		t.Fatal(err)
	}
	if err := m.reloadSessions(); err != nil {
		t.Fatal(err)
	}
	m.width = 120
	m.tab = panelTabSessions
	m.ports = map[string][]int{
		"doc-mate/v1":  {3000},
		"doc-mate/web": {4000},
		"other/api":    {5000},
	}
	view := stripANSI(m.View())
	var statusAt, portsAt []int
	for _, line := range strings.Split(view, "\n") {
		if !strings.Contains(line, "running") {
			continue
		}
		statusAt = append(statusAt, strings.Index(line, "running"))
		portsAt = append(portsAt, strings.Index(line, ":"))
	}
	if len(statusAt) != 3 {
		t.Fatalf("expected 3 session lines, view %q", view)
	}
	for i := 1; i < len(statusAt); i++ {
		if statusAt[i] != statusAt[0] {
			t.Fatalf("status col %v", statusAt)
		}
		if portsAt[i] != portsAt[0] {
			t.Fatalf("ports col %v", portsAt)
		}
	}
}

func applyMsg(m panelModel, msg tea.Msg) (panelModel, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(panelModel), cmd
}

func TestPanelGoBack(t *testing.T) {
	m, _, _ := testPanel(t)
	m.startedAt = time.Now().Add(-time.Second)

	esc, escCmd := applyMsg(m, tea.KeyMsg{Type: tea.KeyEsc})
	back, backCmd := applyMsg(m, backMsg{})
	if escCmd == nil || backCmd == nil {
		t.Fatal("top-level should quit")
	}
	if _, ok := escCmd().(tea.QuitMsg); !ok {
		t.Fatal("esc should quit")
	}
	if _, ok := backCmd().(tea.QuitMsg); !ok {
		t.Fatal("backMsg should quit")
	}
	if esc.child != nil || back.child != nil {
		t.Fatal("top-level child")
	}

	m.confirm = "session:doc-mate/v1"
	esc, escCmd = applyMsg(m, tea.KeyMsg{Type: tea.KeyEsc})
	m.confirm = "session:doc-mate/v1"
	back, backCmd = applyMsg(m, backMsg{})
	if esc.confirm != "" || back.confirm != "" {
		t.Fatalf("confirm not cleared: %q %q", esc.confirm, back.confirm)
	}
	if escCmd != nil || backCmd != nil {
		t.Fatal("confirm goBack should not quit")
	}

	m.confirm = ""
	m.child = janitorModel{svc: m.svc, embedded: true}
	esc, escCmd = applyMsg(m, tea.KeyMsg{Type: tea.KeyEsc})
	m.child = janitorModel{svc: m.svc, embedded: true}
	back, backCmd = applyMsg(m, backMsg{})
	if escCmd == nil || backCmd == nil {
		t.Fatal("child should return childDoneMsg")
	}
	if _, ok := escCmd().(childDoneMsg); !ok {
		t.Fatal("esc childDone")
	}
	if _, ok := backCmd().(childDoneMsg); !ok {
		t.Fatal("back childDone")
	}
	esc, _ = applyMsg(esc, childDoneMsg{})
	back, _ = applyMsg(back, childDoneMsg{})
	if esc.child != nil || back.child != nil {
		t.Fatal("child should pop")
	}

	m.child = nil
	m.tab = panelTabScan
	m.scan.mode = scanEdit
	esc, escCmd = applyMsg(m, tea.KeyMsg{Type: tea.KeyEsc})
	m.scan.mode = scanEdit
	back, backCmd = applyMsg(m, backMsg{})
	if esc.scan.mode != scanList || back.scan.mode != scanList {
		t.Fatalf("scan edit: %v %v", esc.scan.mode, back.scan.mode)
	}
	if escCmd != nil || backCmd != nil {
		t.Fatal("scan edit should not quit")
	}
}

func TestPanelBackDebounce(t *testing.T) {
	m, _, _ := testPanel(t)
	m.startedAt = time.Now()
	m, cmd := applyMsg(m, backMsg{})
	if cmd != nil {
		if _, ok := cmd().(tea.QuitMsg); ok {
			t.Fatal("debounced backMsg should not quit")
		}
	}
	m, cmd = applyMsg(m, tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("esc should still quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("esc should quit during debounce")
	}
}

func TestPanelFromSelectsRow(t *testing.T) {
	_, svc, _ := testPanel(t)
	s1, err := svc.NewActive("doc-mate", "old")
	if err != nil {
		t.Fatal(err)
	}
	s2, err := svc.NewActive("doc-mate", "new")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.TouchTarget(s2.TmuxTarget); err != nil {
		t.Fatal(err)
	}
	m, err := newPanel(svc, s1.TmuxTarget)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.sFiltered) < 2 {
		t.Fatalf("sessions %d", len(m.sFiltered))
	}
	if m.cursor != 0 {
		t.Fatalf("cursor %d", m.cursor)
	}
	got := m.sFiltered[0].Session
	if got.Name != s1.Name {
		t.Fatalf("from row %s want %s", got.Name, s1.Name)
	}
	view := stripANSI(m.View())
	if !strings.Contains(view, "●") {
		t.Fatalf("missing here mark: %q", view)
	}

	unknown, err := newPanel(svc, "dh-missing:@9")
	if err != nil {
		t.Fatal(err)
	}
	if unknown.cursor != 0 {
		t.Fatalf("unknown from cursor %d", unknown.cursor)
	}
	if unknown.sFiltered[0].Session.Name != s2.Name {
		t.Fatalf("unknown from should be most recent %s", unknown.sFiltered[0].Session.Name)
	}

	viewFrom := "dh-doc-mate~A:" + strings.TrimPrefix(s1.TmuxTarget, "dh-doc-mate:")
	if !strings.Contains(s1.TmuxTarget, ":") {
		viewFrom = "dh-doc-mate~A:" + s1.Name
	}
	marked, err := newPanel(svc, viewFrom)
	if err != nil {
		t.Fatal(err)
	}
	if marked.sFiltered[0].Session.Name != s1.Name {
		t.Fatalf("view from row %s want %s", marked.sFiltered[0].Session.Name, s1.Name)
	}
	if !strings.Contains(stripANSI(marked.View()), "●") {
		t.Fatalf("view origin missing here mark")
	}
}

func TestResolvePanelContext(t *testing.T) {
	fake := tmux.NewFake()
	fake.Current = "dh-main:@5"
	fake.Client = "/dev/ttys000"

	t.Setenv("TMUX", "1")
	from, client := ResolvePanelContext(fake, "", "")
	if from != "dh-main:@5" || client != "/dev/ttys000" {
		t.Fatalf("detect: from=%q client=%q", from, client)
	}
	from, client = ResolvePanelContext(fake, "keep:@1", "")
	if from != "keep:@1" || client != "/dev/ttys000" {
		t.Fatalf("only from: from=%q client=%q", from, client)
	}
	from, client = ResolvePanelContext(fake, "keep:@1", "/dev/keep")
	if from != "keep:@1" || client != "/dev/keep" {
		t.Fatalf("both: from=%q client=%q", from, client)
	}
	from, client = ResolvePanelContext(fake, "dh-doc-mate~A:@2", "/dev/ttys000")
	if from != "dh-doc-mate:@2" || client != "/dev/ttys000" {
		t.Fatalf("normalize view: from=%q client=%q", from, client)
	}

	t.Setenv("TMUX", "")
	from, client = ResolvePanelContext(fake, "", "")
	if from != "" {
		t.Fatalf("outside tmux from=%q", from)
	}
	if client != tmux.TTYName() {
		t.Fatalf("expected tty fallback %q got %q", tmux.TTYName(), client)
	}
}
