package main

import (
	"encoding/json"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var commitID = regexp.MustCompile("^[a-f0-9]{40}$")

// newerInstaller names the installer of the Oni Helper Ryoni carries when that is another one
// than the copy it once installed here. A copy built from a checkout is left alone.
func newerInstaller(home string) string {
	data, err := os.ReadFile(filepath.Join(home, ".local/share/oni-helper/.install.json"))
	var receipt struct {
		Revision string `json:"revision"`
		Bundled  bool   `json:"bundled"`
	}
	if err != nil || json.Unmarshal(data, &receipt) != nil || !receipt.Bundled {
		return ""
	}
	engine, err := exec.LookPath("ryoku-ryoni-engine")
	if err != nil {
		return ""
	}
	if engine, err = filepath.EvalSymlinks(engine); err != nil {
		return ""
	}
	bundle := filepath.Join(filepath.Dir(engine), "../oni-helper")
	revision, err := os.ReadFile(filepath.Join(bundle, "REVISION"))
	carried := strings.TrimSpace(string(revision))
	if err != nil || !commitID.MatchString(carried) || carried == receipt.Revision {
		return ""
	}
	for _, name := range []string{"install.sh", "bin/oni-helper"} {
		if info, err := os.Stat(filepath.Join(bundle, name)); err != nil || !info.Mode().IsRegular() {
			return ""
		}
	}
	return filepath.Join(bundle, "install.sh")
}

// renew runs Ryoni's own installer once as the service starts. Ryoni does this when its window opens,
// which after an update can be days away. The installer restarts this service, so it runs in a
// unit of its own, and it never opens an administrator prompt nobody asked for.
func renew(home string) {
	installer := newerInstaller(home)
	if installer == "" {
		return
	}
	if out, err := exec.Command("systemd-run", "--user", "--collect", "--quiet", "--unit=oni-helper-renew",
		"--setenv=ONI_HELPER_NO_SYSTEM_SETUP=1", "/bin/sh", installer).CombinedOutput(); err != nil {
		log.Printf("Oni Helper did not renew itself: %v %s", err, out)
	}
}
