package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The daemon reads Ryoni's model list and account through commands on PATH.
// Tests that build a real engine would otherwise run the installed Ryoni and
// desktop tools, so every test starts with failing stubs in front of them.
var stubBin string

func TestMain(m *testing.M) {
	// a test that runs this binary again hands its child the same folder
	if dir := os.Getenv("ONI_TEST_STUB_BIN"); dir != "" {
		stubBin = dir
		os.Exit(m.Run())
	}
	dir, err := os.MkdirTemp("", "oni-helper-stub-")
	if err != nil {
		panic(err)
	}
	for _, name := range []string{"ryoku-ryoni-engine", "ryoku-hub", "ryoku", "ryoku-ryoni", "systemctl"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
			panic(err)
		}
	}
	stubBin = dir
	os.Setenv("ONI_TEST_STUB_BIN", dir)
	os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestInstalledToolsAreStubbed(t *testing.T) {
	for _, name := range []string{"ryoku-ryoni-engine", "ryoku-hub", "ryoku", "systemctl"} {
		path, err := exec.LookPath(name)
		if err != nil || filepath.Dir(path) != stubBin {
			t.Fatalf("%s resolves to %q (%v), not the test stub", name, path, err)
		}
	}
}
