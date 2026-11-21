package daemon

import (
	"testing"

	"github.com/rushikesh/devhub/internal/config"
)

func TestDaemonLockSingleInstance(t *testing.T) {
	cfg := config.Default().WithDir(t.TempDir())
	f, held, err := acquireDaemonLock(cfg)
	if err != nil || held || f == nil {
		t.Fatalf("first lock: f=%v held=%v err=%v", f, held, err)
	}
	if _, held2, err := acquireDaemonLock(cfg); err != nil || !held2 {
		t.Fatalf("second lock should report held, got held=%v err=%v", held2, err)
	}
	f.Close()
	f3, held3, err := acquireDaemonLock(cfg)
	if err != nil || held3 {
		t.Fatalf("lock after release: held=%v err=%v", held3, err)
	}
	f3.Close()
}
