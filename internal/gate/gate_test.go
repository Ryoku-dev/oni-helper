package gate

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"ryoku/oni/internal/llm"
)

func TestOnlyConfiguredDestinations(t *testing.T) {
	for _, tc := range []struct {
		base           string
		remote, usable bool
	}{
		{"", false, true},
		{"http://localhost:8080/v1", false, true},
		{"http://[::1]:8080/v1", false, true},
		{"http://localhost.example.org/v1", false, false},
		{"http://192.0.2.1/v1", true, false},
		{"https://example.org/v1", false, false},
		{"https://example.org/v1", true, true},
		{"https://user@example.org/v1", true, false},
		{"https://example.org/v1?arg=1", true, false},
		{"file:///dev/null", true, false},
	} {
		g := Open(Options{BaseURL: tc.base, AllowRemote: tc.remote, Model: "fixture"})
		if (g.Usable("") == "") != tc.usable || g.Usable("different") == "" {
			t.Errorf("base %q, remote %t, problem %q", tc.base, tc.remote, g.Usable(""))
		}
		g.Close()
	}
}

func TestRedirectCannotForwardSelection(t *testing.T) {
	var reached atomic.Bool
	next := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached.Store(true) }))
	defer next.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, next.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	g := Open(Options{BaseURL: server.URL, Model: "fixture"})
	defer g.Close()
	_, err := g.Complete(t.Context(), Completion{Messages: []llm.Message{{Role: llm.RoleUser, Content: "sample"}}}, func(string) {})
	if err == nil || reached.Load() {
		t.Fatal("followed or accepted a redirect")
	}
}

func TestPartialOrOversizedAnswersFail(t *testing.T) {
	for _, data := range []string{
		`data: {"choices":[{"delta":{"content":"partial"}}]}`,
		`data: {"error":{"message":"sample"}}`,
		`data: {"choices":[{"delta":{"content":"` + strings.Repeat("a", answerLimit+1) + `"},"finish_reason":"stop"}]}`,
		"data: [DONE]\n",
	} {
		resp := &http.Response{Body: io.NopCloser(strings.NewReader(data))}
		if err := readAnswer(resp, &CompletionResult{}, func(string) {}); err == nil {
			t.Error("invalid answer accepted")
		}
	}
}

func TestImageIsInline(t *testing.T) {
	msgs := encodeMessages([]llm.Message{{Role: llm.RoleUser, Content: "caption", Images: []llm.Image{{Mime: "image/png", Data: []byte("hello")}}}})
	b, err := json.Marshal(msgs)
	if err != nil || !strings.Contains(string(b), "data:image/png;base64,aGVsbG8=") || !strings.Contains(string(b), "caption") {
		t.Fatalf("image message %s, error %v", b, err)
	}
}

// Errors reach the bubble as written, so they must not name environment variables.
func TestUserMessagesNameNoEnvironmentVariable(t *testing.T) {
	gone := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := gone.URL
	gone.Close()
	g := Open(Options{BaseURL: url, Model: "fixture"})
	defer g.Close()
	_, err := g.Complete(t.Context(), Completion{Messages: []llm.Message{{Role: llm.RoleUser, Content: "x"}}}, func(string) {})
	if err == nil {
		t.Fatal("expected an unreachable error")
	}
	msgs := []string{err.Error()}
	for _, o := range []Options{{BaseURL: "file:///dev/null", Model: "m"}, {BaseURL: "https://example.org/v1", Model: "m"}} {
		b := Open(o)
		msgs = append(msgs, b.Usable(""))
		b.Close()
	}
	for _, m := range msgs {
		if m == "" || strings.Contains(m, "ONI_HELPER") {
			t.Errorf("message %q is empty or names an environment variable", m)
		}
	}
}
