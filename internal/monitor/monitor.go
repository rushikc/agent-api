package monitor

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rushikesh/devhub/internal/registry"
	"github.com/rushikesh/devhub/internal/tmux"
)

type ProcSource interface {
	Children(pid int32) ([]int32, error)
	CPUTimes(pid int32) (float64, error)
	RSS(pid int32) (uint64, error)
	StartTime(pid int32) (int64, error)
}

type Sample struct {
	PIDs     []int32
	CPUPct   float64
	RSSBytes uint64
}

type Sampler struct {
	src  ProcSource
	mu   sync.Mutex
	last map[int32]cpuPoint
}

type cpuPoint struct {
	cpu   float64
	wall  time.Time
	start int64
}

func CPUCap() float64 {
	n := runtime.NumCPU()
	if n < 1 {
		n = 1
	}
	return float64(n) * 100
}

func NewSampler(src ProcSource) *Sampler {
	if src == nil {
		src = &DefaultSource{}
	}
	return &Sampler{src: src, last: map[int32]cpuPoint{}}
}

func WalkTree(src ProcSource, root int32) []int32 {
	if root <= 0 {
		return nil
	}
	seen := map[int32]bool{}
	var walk func(int32)
	walk = func(pid int32) {
		if pid <= 0 || seen[pid] {
			return
		}
		seen[pid] = true
		kids, err := src.Children(pid)
		if err != nil {
			return
		}
		for _, k := range kids {
			walk(k)
		}
	}
	walk(root)
	out := make([]int32, 0, len(seen))
	for pid := range seen {
		out = append(out, pid)
	}
	return out
}

func SumTree(src ProcSource, last map[int32]cpuPoint, now time.Time, root int32) (Sample, map[int32]cpuPoint) {
	next := map[int32]cpuPoint{}
	if root <= 0 {
		return Sample{}, next
	}
	pids := WalkTree(src, root)
	var rss uint64
	var cpu float64
	var used int
	for _, pid := range pids {
		r, err := src.RSS(pid)
		if err == nil {
			rss += r
		}
		ct, err := src.CPUTimes(pid)
		if err != nil {
			continue
		}
		start, _ := src.StartTime(pid)
		next[pid] = cpuPoint{cpu: ct, wall: now, start: start}
		prev, ok := last[pid]
		if !ok {
			continue
		}
		if prev.start != 0 && start != 0 && prev.start != start {
			continue
		}
		dt := now.Sub(prev.wall)
		if dt < time.Second {
			continue
		}
		delta := ct - prev.cpu
		if delta < 0 {
			delta = 0
		}
		cpu += (delta / dt.Seconds()) * 100
		used++
	}
	if used == 0 {
		pct := 0.0
		if len(pids) > 0 {
			pct = -1
		}
		return Sample{PIDs: pids, CPUPct: pct, RSSBytes: rss}, next
	}
	capn := CPUCap()
	if cpu > capn {
		cpu = capn
	}
	if cpu < 0 {
		cpu = 0
	}
	return Sample{PIDs: pids, CPUPct: cpu, RSSBytes: rss}, next
}

func (s *Sampler) Sample(root int32) Sample {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	sample, next := SumTree(s.src, s.last, now, root)
	if s.last == nil {
		s.last = map[int32]cpuPoint{}
	}
	for k, v := range next {
		s.last[k] = v
	}
	for k, v := range s.last {
		if now.Sub(v.wall) > 30*time.Second {
			delete(s.last, k)
		}
	}
	return sample
}

func (s *Sampler) Alive(pid int32) bool {
	if s == nil || pid <= 0 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.src.RSS(pid)
	return err == nil
}

func (s *Sampler) SampleMany(roots []int32) []Sample {
	out := make([]Sample, len(roots))
	for i, r := range roots {
		out[i] = s.Sample(r)
	}
	return out
}

type SessionStats struct {
	ID       int64   `json:"id"`
	Project  string  `json:"project"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Status   string  `json:"status"`
	PIDs     []int32 `json:"pids"`
	CPUPct   float64 `json:"cpu_pct"`
	RSSBytes uint64  `json:"rss_bytes"`
	UptimeS  int64   `json:"uptime_s"`
	Ports    []int   `json:"ports,omitempty"`
}

type Snapshot struct {
	UpdatedAt time.Time      `json:"updated_at"`
	Active    int            `json:"active"`
	Shadow    int            `json:"shadow"`
	CPUPct    float64        `json:"cpu_pct"`
	RSSBytes  uint64         `json:"rss_bytes"`
	Sessions  []SessionStats `json:"sessions"`
}

func BuildSnapshot(sessions []registry.Session, sampler *Sampler) Snapshot {
	now := time.Now()
	snap := Snapshot{UpdatedAt: now, Sessions: make([]SessionStats, 0, len(sessions))}
	for _, s := range sessions {
		st := SessionStats{
			ID:      s.ID,
			Project: s.Project,
			Name:    s.Name,
			Kind:    string(s.Kind),
			Status:  string(s.Status),
			UptimeS: int64(now.Sub(s.CreatedAt).Seconds()),
		}
		if s.Status == registry.StatusRunning && s.PanePID > 0 {
			sample := sampler.Sample(int32(s.PanePID))
			st.PIDs = sample.PIDs
			st.CPUPct = sample.CPUPct
			st.RSSBytes = sample.RSSBytes
			if sample.CPUPct >= 0 {
				snap.CPUPct += sample.CPUPct
			}
			snap.RSSBytes += sample.RSSBytes
		}
		if s.Kind == registry.KindActive && s.Status == registry.StatusRunning {
			snap.Active++
		}
		if s.Kind == registry.KindShadow && s.Status == registry.StatusRunning {
			snap.Shadow++
		}
		snap.Sessions = append(snap.Sessions, st)
	}
	return snap
}

func WriteSnapshot(path string, snap Snapshot) error {
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func ReadSnapshot(path string) (Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Snapshot{}, err
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return Snapshot{}, err
	}
	return snap, nil
}

func FormatCPUPct(pct float64) string {
	if pct < 0 {
		return "…"
	}
	return fmt.Sprintf("%.1f", pct)
}

func FormatListenPorts(ports []int) string {
	if len(ports) == 0 {
		return ""
	}
	seen := map[int]bool{}
	var uniq []int
	for _, p := range ports {
		if p <= 0 || seen[p] {
			continue
		}
		seen[p] = true
		uniq = append(uniq, p)
	}
	sort.Ints(uniq)
	n := len(uniq)
	if n == 0 {
		return ""
	}
	show := uniq
	extra := 0
	if n > 3 {
		show = uniq[:3]
		extra = n - 3
	}
	var b strings.Builder
	for i, p := range show {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, ":%d", p)
	}
	if extra > 0 {
		fmt.Fprintf(&b, " +%d", extra)
	}
	return b.String()
}

func FormatWindowPorts(snap Snapshot, tmuxSession, window string) string {
	project := ""
	if tmux.IsShadowSession(tmuxSession) {
		project = strings.TrimPrefix(tmuxSession, tmux.ShadowPrefix)
	} else if p, ok := tmux.ProjectFromSession(tmuxSession); ok {
		project = p
	}
	if project == "" || window == "" {
		return ""
	}
	for _, s := range snap.Sessions {
		if s.Project == project && s.Name == window {
			ports := FormatListenPorts(s.Ports)
			if ports == "" {
				return ""
			}
			return "⇅ " + ports
		}
	}
	return ""
}

func FormatShort(snap Snapshot) string {
	cpu := "-"
	if snap.CPUPct >= 0 {
		cpu = fmt.Sprintf("%.1f%%", snap.CPUPct)
	}
	return fmt.Sprintf("%d active | %d shadow | %s | %s", snap.Active, snap.Shadow, cpu, formatBytes(snap.RSSBytes))
}

func formatBytes(n uint64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	gb := float64(n) / (1024 * 1024 * 1024)
	if gb >= 1 {
		return fmt.Sprintf("%.1f GB", gb)
	}
	mb := float64(n) / (1024 * 1024)
	if mb >= 1 {
		return fmt.Sprintf("%.0f MB", math.Round(mb))
	}
	return fmt.Sprintf("%.0f KB", float64(n)/1024)
}
