//go:build linux && !arm64 && rm1

package remarkable

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckRM1Machine(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	missing := filepath.Join(dir, "missing")

	accepted := []string{"reMarkable 1.0\x00", "reMarkable Prototype 1\n"}
	for i, name := range accepted {
		if err := checkRM1Machine([]string{write("ok"+string(rune('a'+i)), name)}); err != nil {
			t.Errorf("%q rejected: %v", name, err)
		}
	}

	err := checkRM1Machine([]string{missing, write("rm2", "reMarkable 2.0\x00")})
	if err == nil {
		t.Fatal("a reMarkable 2 was accepted")
	}
	if !strings.Contains(err.Error(), "reMarkable 2.0") {
		t.Errorf("error does not name the device found: %v", err)
	}

	// The first readable file decides.
	if err := checkRM1Machine([]string{write("first", "reMarkable 1.0"), write("second", "reMarkable 2.0")}); err != nil {
		t.Errorf("first file should decide: %v", err)
	}

	// Nothing to read: do not refuse to start on a guess.
	if err := checkRM1Machine([]string{missing}); err != nil {
		t.Errorf("unidentifiable board rejected: %v", err)
	}
}
