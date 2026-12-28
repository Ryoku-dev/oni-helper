package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ryoku/oni/internal/gate"
	"ryoku/oni/wire"
)

func setup(t *testing.T, url, model string) *Engine {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("ONI_HELPER_MODEL", model)
	t.Setenv("ONI_HELPER_BASE_URL", url)
	t.Setenv("ONI_HELPER_ALLOW_REMOTE", "")
	t.Setenv("ONI_HELPER_API_KEY", "test-only-value")
	e := New()
	t.Cleanup(e.Close)
	return e
}

func TestEmberStatus(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	script := `#!/bin/sh
case "$*" in
  'account ember status') printf '%s\n' "$EMBER" ;;
  'account status') printf '%s\n' "$ACCOUNT" ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "ryoku-hub"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	e := setup(t, "", "")
	for _, c := range []struct{ ember, account, why string }{
		{`{"connected":false}`, `{"state":"signed_out"}`, "Sign in to use Ember"},
		{`{"connected":false}`, `{"state":"signed_in","ember":{"entitlement":false}}`, "Ember needs a Ryoku Ember plan"},
		{`{"connected":true,"active":true}`, `{}`, ""},
		{`{}`, `{"state":"unavailable"}`, "Could not check Ryoku Ember. Try again."},
		{`{"connected":true,"active":false,"reason":"unsupported_country"}`, `{"state":"signed_in","ember":{"entitlement":true}}`, "Ember isn’t available in your country yet."},
		{`{"connected":true,"active":false,"reason":"account_on_hold"}`, `{"state":"signed_in","ember":{"entitlement":true}}`, "This account is on hold. Write to contact@ryoku.dev."},
		{`{"connected":true,"active":false,"reason":"consent_required"}`, `{"state":"signed_in","ember":{"entitlement":true}}`, "Accept the current Account terms to use Ember"},
		{`{"connected":true,"active":true,"reason":"free_asks_used","asks":{"limit":20,"left":0}}`, `{}`, "You have no free asks left. Get Ryoku Ember, or choose another model."},
		{`{"connected":true,"active":true,"reason":"free_asks_paused","asks":{"limit":20,"left":9}}`, `{}`, "Free asks are used up for everyone right now. Choose another model."},
		{`{"connected":true,"active":false,"reason":"not_entitled"}`, `{}`, "Ember needs a Ryoku Ember plan"},
	} {
		t.Setenv("EMBER", c.ember)
		t.Setenv("ACCOUNT", c.account)
		out, err := e.Call(t.Context(), nil, "helper", "status")
		var status wire.HelperStatus
		if err != nil || json.Unmarshal(out, &status) != nil || status.Ready != (c.why == "") || status.Why != c.why {
			t.Fatalf("Ember status for %s / %s = %s (%v), want reason %q", c.ember, c.account, out, err, c.why)
		}
		if status.UsedPercent != nil {
			t.Fatalf("Ember status for %s says %v%% is used, though nothing told it", c.ember, *status.UsedPercent)
		}
	}
	for said, want := range map[string]string{
		`{"connected":true,"active":true,"asks":{"limit":20,"left":13}}`: `{"limit":20,"left":13}`,
		// with none left the window needs the time the next one comes back
		`{"connected":true,"active":true,"reason":"free_asks_used","asks":{"limit":10,"left":0,"nextAt":1798502400000}}`: `{"limit":10,"left":0,"nextAt":1798502400000}`,
		`{"connected":true,"active":true,"asks":{"limit":20,"left":0}}`:                                                  `{"limit":20,"left":0}`,
		`{"connected":true,"active":true,"asks":{"limit":20,"left":21}}`:                                                 "",
		`{"connected":true,"active":true,"asks":null,"usedPercent":4}`:                                                   "",
	} {
		t.Setenv("EMBER", said)
		out, err := e.Call(t.Context(), nil, "helper", "status")
		var status struct{ Asks json.RawMessage }
		if err != nil || json.Unmarshal(out, &status) != nil || string(status.Asks) != want {
			t.Fatalf("Ember status for %s = %s (%v), want asks %q", said, out, err, want)
		}
	}
	// the share used comes through only as a percentage from a working plan
	for said, want := range map[string]string{
		`{"connected":true,"active":true,"usedPercent":93.1}`: "93.1",
		`{"connected":true,"active":true,"usedPercent":0}`:    "0",
		`{"connected":true,"active":true,"usedPercent":140}`:  "",
		`{"connected":true,"active":true,"usedPercent":null}`: "",
	} {
		t.Setenv("EMBER", said)
		out, err := e.Call(t.Context(), nil, "helper", "status")
		var status struct{ UsedPercent json.RawMessage }
		if err != nil || json.Unmarshal(out, &status) != nil || string(status.UsedPercent) != want {
			t.Fatalf("Ember status for %s = %s (%v), want used %q", said, out, err, want)
		}
	}
}

func TestMenusAndSavedItemsNeedNoModel(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	e := setup(t, "", "")
	ctx := t.Context()
	var st wire.HelperStatus
	b, err := e.Call(ctx, nil, "helper", "status")
	// No desktop account command is available, but local menus and saving still work.
	if err != nil || json.Unmarshal(b, &st) != nil || st.Ready || st.Model != "ember" {
		t.Fatalf("status=%s error=%v", b, err)
	}
	var a wire.HelperAction
	in := []byte(`{"title":"Review","prompt":"Review the selected words."}`)
	b, err = e.Call(ctx, in, "helper", "action", "save")
	if err != nil || json.Unmarshal(b, &a) != nil || a.ID == "" {
		t.Fatalf("save=%s error=%v", b, err)
	}
	b, err = e.Call(ctx, nil, "helper", "actions")
	if err != nil || !strings.Contains(string(b), a.ID) || !strings.Contains(string(b), "translate") {
		t.Fatalf("missing saved or built-in action: %v", err)
	}
	if _, err = e.Call(ctx, nil, "helper", "action", "remove", a.ID); err != nil {
		t.Fatal(err)
	}
	b, err = e.Call(ctx, nil, "helper", "actions")
	if err != nil || strings.Contains(string(b), a.ID) {
		t.Fatalf("removed action still present: %v", err)
	}
	_, err = e.Call(ctx, []byte(`{"text":"sample test-only-value"}`), "helper", "keep")
	if err != nil {
		t.Fatal(err)
	}
	b, err = e.Call(ctx, nil, "helper", "excerpts")
	if err != nil || strings.Contains(string(b), "test-only-value") || !strings.Contains(string(b), "sample [redacted]") {
		t.Fatalf("excerpt not scrubbed: %v", err)
	}
	for _, file := range []string{"actions.json", "excerpts.json"} {
		info, err := os.Stat(filepath.Join(os.Getenv("XDG_DATA_HOME"), "oni-helper", file))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("%s permissions: %v, %v", file, info, err)
		}
	}
	// Ember goes through Ryoni's engine; without it installed the ask is refused
	t.Setenv("PATH", t.TempDir())
	var events strings.Builder
	err = e.Stream(ctx, []byte(`{"action":"ask","prompt":"Can this run?"}`), func(b []byte) { events.Write(b) }, "helper", "run")
	if err == nil && !strings.Contains(events.String(), "Install Ryoni") {
		t.Fatalf("ran without Ryoni's engine: %s", events.String())
	}
}

func TestOneModelAndSessionThreads(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := requests.Add(1)
		var in struct {
			Model    string
			Messages []json.RawMessage
			Tools    json.RawMessage
			Stream   bool
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Error(err)
			return
		}
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-only-value" || !in.Stream || in.Model != "my-model" || in.Tools != nil {
			t.Error("unexpected model request")
		}
		if len(in.Messages) != int(n)*2 {
			t.Errorf("message count = %d on request %d", len(in.Messages), n)
		}
		if n == 2 && !strings.Contains(string(in.Messages[2]), "test answer") {
			t.Error("follow-up lost previous answer")
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"test answer"}}]}`)
	}))
	defer server.Close()
	// the model list asks Ryoni first: never the installed one
	t.Setenv("PATH", t.TempDir())
	e := setup(t, server.URL+"/v1/", "my-model")
	ctx := t.Context()
	for _, verb := range []string{"status", "models"} {
		b, err := e.Call(ctx, nil, "helper", verb)
		if err != nil || !strings.Contains(string(b), "my-model") {
			t.Fatalf("%s: %s %v", verb, b, err)
		}
	}
	if requests.Load() != 0 {
		t.Fatal("the menu contacted the model server")
	}
	var event wire.HelperEvent
	for _, q := range []string{"First question", "Another one"} {
		b, _ := json.Marshal(wire.HelperRunArgs{Thread: event.Thread, Prompt: q})
		err := e.Stream(ctx, b, func(v []byte) {
			event = wire.HelperEvent{}
			if err := json.Unmarshal(v, &event); err != nil {
				t.Error(err)
			}
		}, "helper", "run")
		if err != nil || event.Kind != "done" || event.Thread == "" || event.Text != "test answer" {
			t.Fatalf("event=%+v error=%v", event, err)
		}
	}
	if requests.Load() != 2 {
		t.Fatal("wrong request count")
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("XDG_DATA_HOME"), "oni-helper")); !os.IsNotExist(err) {
		t.Fatal("normal conversations wrote data to disk")
	}
}

func TestCancelReleasesStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	e := setup(t, server.URL, "test")
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var last wire.HelperEvent
	err := e.Stream(ctx, []byte(`{"prompt":"test"}`), func(b []byte) {
		last = wire.HelperEvent{}
		if err := json.Unmarshal(b, &last); err != nil {
			t.Error(err)
		}
		if last.Kind == "delta" {
			cancel()
		}
	}, "helper", "run")
	if !errors.Is(err, context.Canceled) || last.Code != "cancelled" {
		t.Fatalf("event=%+v error=%v", last, err)
	}
}

func TestReadAloudUsesLocalVoicesOnly(t *testing.T) {
	e := setup(t, "", "")
	b, err := e.Call(t.Context(), nil, "helper", "voices")
	var voices wire.HelperVoicesResult
	if err != nil || json.Unmarshal(b, &voices) != nil {
		t.Fatalf("voices error: %v", err)
	}
	for _, v := range voices.Voices {
		if v.Engine != "piper" {
			t.Fatalf("non-local voice %q", v.ID)
		}
	}
	err = e.Stream(t.Context(), []byte(`{"text":"example","voice":"openai:alloy"}`), func([]byte) { t.Error("remote speech started") }, "helper", "speak")
	if err == nil || !strings.Contains(err.Error(), "Piper") {
		t.Fatalf("remote speech: %v", err)
	}
}

// A model change keeps the open thread, and Regenerate can answer it once
// on another listed model. A model outside the list is refused.
func TestRunTargetKeepsThread(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"first answer"}}]}`)
	}))
	defer server.Close()
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	script := `#!/bin/sh
if [ "$*" = "oni-helper models" ]; then
	echo '[{"harness":"pi","provider":"local","model":"next","name":"Next Model","group":"pi"}]'
	exit 0
fi
/usr/bin/cat >> "$(/usr/bin/dirname "$0")/asked"
printf '%s\n' '{"delta":"second answer"}' '{"done":true}'
`
	if err := os.WriteFile(filepath.Join(bin, "ryoku-ryoni-engine"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	e := setup(t, server.URL, "first")
	// the local server is the chosen model, though Ryoni does not list it
	if b, err := e.Call(t.Context(), nil, "helper", "models"); err != nil || !strings.Contains(string(b), `"id":"pi/local/next"`) || !strings.Contains(string(b), `"name":"first"`) {
		t.Fatalf("models = %s, %v", b, err)
	}
	ask := func(args wire.HelperRunArgs) (start, last wire.HelperEvent, err error) {
		payload, _ := json.Marshal(args)
		err = e.Stream(t.Context(), payload, func(raw []byte) {
			var ev wire.HelperEvent
			json.Unmarshal(raw, &ev)
			if ev.Kind == "start" {
				start = ev
			}
			last = ev
		}, "helper", "run")
		return
	}
	_, first, err := ask(wire.HelperRunArgs{Prompt: "private first question"})
	if err != nil || first.Kind != "done" || first.Thread == "" {
		t.Fatal("first answer", first, err)
	}
	start, again, err := ask(wire.HelperRunArgs{Thread: first.Thread, Regenerate: true, Model: "pi/local/next"})
	if err != nil || again.Text != "second answer" || again.Thread != first.Thread || start.ModelName != "Next Model" || again.ModelName != "Next Model" {
		t.Fatalf("regenerate on another model: start %+v, last %+v, %v", start, again, err)
	}
	asked, _ := os.ReadFile(filepath.Join(bin, "asked"))
	if !strings.Contains(string(asked), "private first question") || !strings.Contains(string(asked), `"model":"next"`) {
		t.Fatalf("the regenerate did not carry the thread to the chosen model: %s", asked)
	}
	_, follow, err := ask(wire.HelperRunArgs{Thread: first.Thread, Prompt: "and more"})
	if err != nil || follow.Text != "first answer" || follow.Thread != first.Thread {
		t.Fatal("follow-up on the chosen model", follow, err)
	}
	// the chosen model changes; the thread goes on with it
	e.SetTarget(gate.Target{Harness: "pi", Provider: "local", Model: "next"})
	_, moved, err := ask(wire.HelperRunArgs{Thread: first.Thread, Prompt: "once more"})
	if err != nil || moved.Text != "second answer" || moved.Thread != first.Thread {
		t.Fatal("thread after a model change", moved, err)
	}
	if _, _, err = ask(wire.HelperRunArgs{Thread: first.Thread, Prompt: "elsewhere", Model: "pi/local/other"}); err == nil || !strings.Contains(err.Error(), "not in Oni Helper's list") {
		t.Fatalf("an unlisted model ran: %v", err)
	}
}

// The model menu lists what Ryoni offers, with Ember's real state, and
// still shows the current model when Ryoni cannot answer.
func TestModelListFromRyoni(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	files := map[string]string{
		"ryoku-ryoni-engine": `#!/bin/sh
test "$*" = "oni-helper models" || exit 2
echo '[{"harness":"ryoni","provider":"pool","model":"auto","name":"Ryoni Auto","group":"ryoni","default":true},
{"harness":"ryoni","provider":"pool","model":"free","name":"Ryoni Free","group":"ryoni"},
{"harness":"ryoni","provider":"pool","model":"paid","name":"Ryoni Paid","group":"ryoni","why":"Add a paid provider key in Ryoni"},
{"harness":"ryoni","provider":"ember","model":"ember","name":"Ryoku Ember","group":"ember","vision":true},
{"harness":"pi","provider":"local","model":"chat:v1","name":"Chat","group":"pi","local":true},
{"harness":"claude","provider":"anthropic","model":"x","name":"Refused","group":"claude"}]'
`,
		"ryoku-hub": `#!/bin/sh
echo '{"connected":true,"active":false,"reason":"limit_reached"}'
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	e := setup(t, "", "")
	var rows []struct {
		ID, Name, Group, Why, Action string
		Vision, Local, Default       bool
	}
	b, err := e.Call(t.Context(), nil, "helper", "models")
	if err != nil || json.Unmarshal(b, &rows) != nil || len(rows) != 5 {
		t.Fatalf("models = %s (%v)", b, err)
	}
	if rows[0].ID != "ryoni/pool/auto" || !rows[0].Default || rows[2].Why == "" || rows[4].ID != "pi/local/chat:v1" || !rows[4].Local {
		t.Fatalf("rows = %+v", rows)
	}
	if ember := rows[3]; ember.Group != "ember" || ember.Why != "Ember’s usage limit has been reached." || ember.Action != "ember-account" || !ember.Vision {
		t.Fatalf("Ember row = %+v", ember)
	}
	os.Remove(filepath.Join(bin, "ryoku-ryoni-engine"))
	b, err = e.Call(t.Context(), nil, "helper", "models")
	if err != nil || json.Unmarshal(b, &rows) != nil || len(rows) != 1 || rows[0].ID != "ryoni/ember/ember" {
		t.Fatalf("without Ryoni, models = %s (%v)", b, err)
	}
}
