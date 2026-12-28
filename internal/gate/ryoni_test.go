package gate

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ryoku/oni/internal/llm"
	"ryoku/oni/wire"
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

// The question's id goes to Ryoni, and the free asks left come back while it works.
func TestRyoniCredits(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":/usr/bin")
	t.Setenv("FIXTURE", dir)
	script := `#!/bin/sh
cat > "$FIXTURE/in"
printf '%s\n' '{"credits":{"limit":10,"left":1,"nextAt":1798502400000,"cost":1}}' '{"delta":"Hi"}' '{"credits":{"limit":10,"left":11}}' '{"credits":{"limit":10,"left":0,"nextAt":null}}' '{"done":true}'
`
	if err := os.WriteFile(filepath.Join(dir, "ryoku-ryoni-engine"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	var got []wire.HelperAsks
	c := Completion{Messages: []llm.Message{{Role: llm.RoleUser, Content: "q"}}, Ask: "0b9f6c1e-3d1a-4c55-9a0f-2f6f3a1b7c20",
		Asks: func(a wire.HelperAsks) { got = append(got, a) }}
	out, err := Ryoni(Ember).Complete(t.Context(), c, func(string) {})
	want := []wire.HelperAsks{{Limit: 10, Left: 1, NextAt: 1798502400000}, {Limit: 10}}
	if err != nil || out.Text != "Hi" || !slices.Equal(got, want) {
		t.Fatal(out, err, got)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "in"))
	var sent struct {
		Ask     string
		Credits bool
	}
	if json.Unmarshal(raw, &sent) != nil || sent.Ask != c.Ask || !sent.Credits {
		t.Fatalf("sent %s", raw)
	}
}

// The window picks its words and its main button by this code: a lost one offers Retry, which gives the same refusal.
func TestRyoniKeepsWhyAnAppsJobEnded(t *testing.T) {
	for given, want := range map[string]string{
		"free_asks_used": "free_asks_used", "free_asks_paused": "free_asks_paused", "account_on_hold": "account_on_hold",
		"entitlement": "entitlement", "ember-signin": "ember-signin", "Not a code!": wire.CodeUnavailable, "": wire.CodeUnavailable,
	} {
		frame, _ := json.Marshal(map[string]string{"error": "No.", "code": given})
		_, err := readRyoni(strings.NewReader(string(frame)+"\n"), func(string) {}, func(wire.HelperStep) {}, func(string) {}, nil)
		if got, ok := err.(*wire.Error); !ok || got.Code != want || got.Message != "No." {
			t.Errorf("%q became %v, want %q", given, err, want)
		}
	}
}
