package cli

import "testing"

func TestScriptNameReserved(t *testing.T) {
	root := newRoot()
	if err := scriptNameAllowed(root, "ls"); err == nil {
		t.Fatal("ls is a command")
	}
	if err := scriptNameAllowed(root, "attach"); err == nil {
		t.Fatal("attach is a command")
	}
	if err := scriptNameAllowed(root, "add-script"); err == nil {
		t.Fatal("add-script is a command")
	}
	if err := scriptNameAllowed(root, "local-api"); err != nil {
		t.Fatal(err)
	}
	if err := scriptNameAllowed(root, "has space"); err == nil {
		t.Fatal("space should be rejected")
	}
	if err := scriptNameAllowed(root, "-bad"); err == nil {
		t.Fatal("leading dash should be rejected")
	}
}
