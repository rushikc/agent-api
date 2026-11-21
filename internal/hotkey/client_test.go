package hotkey

import (
	"strings"
	"testing"
)

func TestParseMostRecentClient(t *testing.T) {
	name, ok := ParseMostRecentClient("100|/dev/ttys001\n90|/dev/ttys000\n")
	if !ok || name != "/dev/ttys001" {
		t.Fatalf("got %q %v", name, ok)
	}
	if _, ok := ParseMostRecentClient("100_/dev/ttys001\n"); ok {
		t.Fatal("underscore garbage should not parse")
	}
	if _, ok := ParseMostRecentClient("100\t/dev/ttys001\n"); ok {
		t.Fatal("tab should not parse")
	}
	if _, ok := ParseMostRecentClient(""); ok {
		t.Fatal("empty")
	}
}

func TestTrustHint(t *testing.T) {
	if TrustHint(false, "false", false, nil) != "" {
		t.Fatal("not running")
	}
	if TrustHint(true, "true", true, nil) != "" {
		t.Fatal("trusted")
	}
	got := TrustHint(true, "false", false, nil)
	if got == "" || !strings.Contains(got, "Accessibility") {
		t.Fatalf("%q", got)
	}
	if TrustHint(true, "true", false, nil) != "" {
		t.Fatal("trusted state must not print rebuild hint")
	}
}

func TestFormatClientLookupNoClient(t *testing.T) {
	if !strings.Contains(errNoTmuxClient.Error(), "open a devhub terminal") {
		t.Fatal(errNoTmuxClient)
	}
}
