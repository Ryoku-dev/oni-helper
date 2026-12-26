package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheServiceRenewsItselfFromRyoniOnce(t *testing.T) {
	root := t.TempDir()
	home, app, bin := filepath.Join(root, "home"), filepath.Join(root, "opt/ryoni"), filepath.Join(root, "bin")
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	old, next := strings.Repeat("a", 40), strings.Repeat("b", 40)
	receipt := filepath.Join(home, ".local/share/oni-helper/.install.json")
	calls := filepath.Join(root, "calls")
	put(filepath.Join(app, "bin/ryoku-ryoni-engine"), "#!/bin/sh\n")
	put(filepath.Join(app, "oni-helper/install.sh"), "")
	put(filepath.Join(app, "oni-helper/bin/oni-helper"), "")
	put(filepath.Join(app, "oni-helper/REVISION"), next+"\n")
	put(filepath.Join(bin, "systemd-run"), "#!/bin/sh\necho \"$*\" >> "+calls+"\n")
	if err := os.Symlink(filepath.Join(app, "bin/ryoku-ryoni-engine"), filepath.Join(bin, "ryoku-ryoni-engine")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	ran := func() string {
		os.Remove(calls)
		renew(home)
		out, _ := os.ReadFile(calls)
		return string(out)
	}

	if got := ran(); got != "" {
		t.Fatalf("nothing is installed, yet it ran %q", got)
	}
	put(receipt, `{"revision":"`+old+`","bundled":true}`)
	got := ran()
	if !strings.Contains(got, "ONI_HELPER_NO_SYSTEM_SETUP=1 /bin/sh "+filepath.Join(app, "oni-helper/install.sh")) {
		t.Fatalf("an older copy did not run Ryoni's installer: %q", got)
	}
	put(receipt, `{"revision":"`+next+`","bundled":true}`)
	if got := ran(); got != "" {
		t.Fatalf("the same copy ran the installer again: %q", got)
	}
	// built from a checkout: the installer restarts the service, which must not take the copy back
	put(receipt, `{"revision":"`+old+`","bundled":false}`)
	if got := ran(); got != "" {
		t.Fatalf("a checkout's copy was replaced: %q", got)
	}
	put(receipt, `{"revision":"`+old+`","bundled":true}`)
	put(filepath.Join(app, "oni-helper/REVISION"), "half a file")
	if got := ran(); got != "" {
		t.Fatalf("a broken bundle was installed: %q", got)
	}
}
