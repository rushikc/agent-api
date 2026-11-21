package hotkey

import "testing"

func TestParseCodesignVerboseAdhoc(t *testing.T) {
	in := `Executable=/Users/me/bin/devhub-hotkey
Identifier=com.rushikesh.devhub.hotkey
Format=Mach-O thin (arm64)
CodeDirectory v=20400 size=500 flags=0x2(adhoc) hashes=10+2 location=embedded
Signature=adhoc
Info.plist=not bound
TeamIdentifier=not set
Sealed Resources=none
Internal requirements count=0 size=12
`
	got := ParseCodesignVerbose(in)
	want := "signature: ad-hoc (will re-prompt on rebuild)"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestParseCodesignVerboseDevhubDev(t *testing.T) {
	in := `Executable=/Users/me/bin/devhub-hotkey
Identifier=com.rushikesh.devhub.hotkey
Format=Mach-O thin (arm64)
CodeDirectory v=20400 size=612 flags=0x0(none) hashes=13+2 location=embedded
Signature size=1234
Authority=devhub-dev
Signed Time=Nov 22, 2026 at 02:00:00
Info.plist=not bound
TeamIdentifier=not set
Sealed Resources=none
Internal requirements count=1 size=72
`
	got := ParseCodesignVerbose(in)
	want := "signature: devhub-dev (stable)"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestParseCodesignVerboseOtherAuthority(t *testing.T) {
	got := ParseCodesignVerbose("Authority=Apple Development: Example\n")
	want := "signature: Apple Development: Example (stable)"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
