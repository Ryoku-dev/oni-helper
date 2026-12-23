package gate

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ryoku/oni/internal/llm"
)

func TestRyoniHarnessRoute(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":/usr/bin")
	t.Setenv("FIXTURE", dir)
	script := `#!/bin/sh
set -eu
test "$#" = 1 && test "$1" = oni-helper || exit 42
cat > "$FIXTURE/in"
case "$MODE" in
  ok) printf '%s\n' '{"delta":"Hi "}' '{"delta":"there"}' '{"done":true}' ;;
  error) printf '%s\n' '{"error":"Please sign in to Pi."}'; exit 1 ;;
  hung) printf '%s\n' '{"delta":"first"}'; exec sleep 30 ;;
  partial) printf '%s\n' '{"delta":"incomplete"}' ;;
  broken) printf '%s\n' '{"done":true}' '{"delta":"late"}' ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "ryoku-ryoni-engine"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	g := Ryoni(Target{Harness: "pi", Provider: "acme", Model: "small"})
	c := Completion{Messages: []llm.Message{{Role: llm.RoleUser, Content: "private question"}}}
	for _, mode := range []string{"ok", "error", "hung", "partial", "broken"} {
		t.Setenv("MODE", mode)
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		var text strings.Builder
		out, err := g.Complete(ctx, c, func(delta string) {
			text.WriteString(delta)
			if mode == "hung" {
				cancel()
			}
		})
		cancel()
		if mode == "ok" {
			if err != nil || out.Model != "small" || out.Provider != "acme" || out.Text != "Hi there" || text.String() != out.Text {
				t.Fatal(out, err)
			}
			raw, _ := os.ReadFile(filepath.Join(dir, "in"))
			var req struct {
				Target
				Messages []message
			}
			if json.Unmarshal(raw, &req) != nil || req.Harness != "pi" || req.Provider != "acme" || req.Model != "small" || len(req.Messages) != 1 || req.Messages[0].Content != "private question" {
				t.Fatal("wrong route or input")
			}
		} else if err == nil || mode == "error" && !strings.Contains(err.Error(), "sign in") || mode == "hung" && err != context.Canceled {
			t.Fatalf("%s returned %v", mode, err)
		}
		// a broken reply says what happened; the popup offers another model, not Ryoni's settings
		if want := map[string]string{"partial": "stopped before the answer was complete", "broken": "could not read"}[mode]; want != "" &&
			(!strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "settings")) {
			t.Fatalf("%s said %q", mode, err)
		}
	}
}
