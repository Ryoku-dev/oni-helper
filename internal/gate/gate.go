// Package gate adapts the original assistant's completion interface to one
// explicitly selected Ryoni model or OpenAI-compatible server.
package gate

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"ryoku/oni/internal/llm"
	"ryoku/oni/wire"
)

type Completion struct {
	Model, Class, Conversation string
	Messages                   []llm.Message
	// App is set for a job in an app. Step then hears its tools, plan and
	// what it shows.
	App  *wire.HelperApp
	Step func(wire.HelperStep)
	// From hears which model really answers, once Ryoni knows.
	From func(name, provider string)
	// Ask is this question's id: a Retry carries the same one. Asks hears what is
	// left of the free asks while the answer is written.
	Ask  string
	Asks func(wire.HelperAsks)
}

type CompletionResult struct {
	Text, Model, Provider, ModelName, ProviderName string
	Input, Output                                  int
}

type Options struct {
	BaseURL, Model, APIKey string
	AllowRemote            bool
}

type Gate struct {
	client                                              *http.Client
	endpoint, provider, model, apiKey, problem, harness string
	local                                               bool
}

func Open(o Options) *Gate {
	g := &Gate{model: strings.TrimSpace(o.Model), apiKey: o.APIKey}
	base := strings.TrimSpace(o.BaseURL)
	if base == "" {
		base = "http://127.0.0.1:11434/v1"
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		g.problem = "The model server address is not valid. Choose a model in Ryoni."
		return g
	}
	host := u.Hostname()
	g.local = net.ParseIP(host).IsLoopback() || strings.EqualFold(host, "localhost")
	if strings.EqualFold(host, "localhost") {
		// Keep localhost on loopback even with a custom host resolver.
		port := u.Port()
		u.Host = "127.0.0.1"
		if port != "" {
			u.Host = net.JoinHostPort(u.Host, port)
		}
	}
	if !g.local && (!o.AllowRemote || u.Scheme != "https") {
		g.problem = "A model on another computer needs an https address and your approval."
		return g
	}
	if g.model == "" {
		g.problem = "Choose a model in Ryoni to start asking questions."
		return g
	}
	g.provider = host
	g.endpoint = u.JoinPath("chat/completions").String()
	// Bypass proxy environment variables. Never let an upstream redirect the
	// user's selections, images or credentials to a different endpoint.
	transport := &http.Transport{IdleConnTimeout: 30 * time.Second}
	g.client = &http.Client{Transport: transport, Timeout: 2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return g
}

func (g *Gate) Close() {
	if g.client != nil {
		g.client.CloseIdleConnections()
	}
}

func (g *Gate) Status() wire.GateStatus       { return wire.GateStatus{On: true} }
func (g *Gate) Names(string) (string, string) { return g.model, g.provider }
func (g *Gate) Local() bool                   { return g.local }

func (g *Gate) Usable(model string) string {
	if g.problem != "" {
		return g.problem
	}
	if model != "" && model != g.model {
		return "Choose the configured Oni Helper model."
	}
	return ""
}

type message struct {
	Role    llm.Role `json:"role"`
	Content any      `json:"content"`
}

func encodeMessages(in []llm.Message) []message {
	messages := make([]message, 0, len(in))
	for _, m := range in {
		var content any = m.Content
		if len(m.Images) > 0 {
			parts := []any{map[string]string{"type": "text", "text": m.Content}}
			for _, image := range m.Images {
				data := "data:" + image.Mime + ";base64," + base64.StdEncoding.EncodeToString(image.Data)
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": data}})
			}
			content = parts
		}
		messages = append(messages, message{Role: m.Role, Content: content})
	}
	return messages
}

func (g *Gate) Complete(ctx context.Context, c Completion, delta func(string)) (CompletionResult, error) {
	var out CompletionResult
	if why := g.Usable(c.Model); why != "" {
		return out, wire.NewError(wire.CodeUnavailable, why)
	}
	if g.harness != "" {
		return g.askRyoni(ctx, c, delta)
	}
	if c.App != nil {
		return out, wire.NewError("no-tools-model", "This model cannot do jobs in apps. Choose Ryoku Ember, Ryoni Auto or Ryoni Free from the model menu.")
	}
	raw, err := json.Marshal(map[string]any{"model": g.model, "messages": encodeMessages(c.Messages), "stream": true})
	if err != nil {
		return out, wire.NewError(wire.CodeInvalid, "Could not prepare the question.")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.endpoint, bytes.NewReader(raw))
	if err != nil {
		return out, wire.NewError(wire.CodeInvalid, "Could not prepare the question. Try again.")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream, application/json")
	if g.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+g.apiKey)
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return out, wire.NewError(wire.CodeUnavailable, "Could not reach the model server. Check that it is running, or choose another model in Ryoni.")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, wire.NewError(wire.CodeUnavailable, fmt.Sprintf("The model server returned HTTP %d. Check the server and model settings.", resp.StatusCode))
	}
	out.Provider, out.ProviderName, out.Model, out.ModelName = g.provider, g.provider, g.model, g.model
	err = readAnswer(resp, &out, delta)
	return out, err
}

const answerLimit = 256 << 10
const responseLimit = 8 << 20

type chunk struct {
	Choices []struct {
		Delta   struct{ Content string } `json:"delta"`
		Message struct{ Content string } `json:"message"`
		Finish  string                   `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		In  int `json:"prompt_tokens"`
		Out int `json:"completion_tokens"`
	} `json:"usage"`
	Error json.RawMessage `json:"error"`
}

func readAnswer(resp *http.Response, out *CompletionResult, delta func(string)) error {
	invalid := wire.NewError(wire.CodeUnavailable, "The model server did not return a complete text answer.")
	var text strings.Builder
	finished := false
	accept := func(data []byte) error {
		var part chunk
		if json.Unmarshal(data, &part) != nil || (len(part.Error) > 0 && string(part.Error) != "null") {
			return invalid
		}
		if part.Usage.In+part.Usage.Out > 0 {
			out.Input, out.Output = part.Usage.In, part.Usage.Out
		}
		if len(part.Choices) == 0 {
			return nil
		}
		first := part.Choices[0]
		if first.Finish != "" {
			finished = true
		}
		value := first.Delta.Content
		if value == "" {
			value = first.Message.Content
		}
		if len(value) > 0 {
			if text.Len()+len(value) > answerLimit {
				return wire.NewError(wire.CodeTooLarge, "The answer is too long for Oni Helper.")
			}
			text.WriteString(value)
			delta(value)
		}
		return nil
	}
	reader := &io.LimitedReader{R: resp.Body, N: responseLimit + 1}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		data, err := io.ReadAll(reader)
		if err != nil {
			return invalid
		}
		if err := accept(data); err != nil {
			return err
		}
		finished = true
	} else {
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 4096), 2<<20)
		for scanner.Scan() {
			line, ok := strings.CutPrefix(scanner.Text(), "data:")
			if !ok {
				continue
			}
			line = strings.TrimSpace(line)
			if line == "[DONE]" {
				finished = true
				break
			}
			if err := accept([]byte(line)); err != nil {
				return err
			}
		}
		if scanner.Err() != nil {
			return invalid
		}
	}
	if !finished || reader.N <= 0 || text.Len() == 0 {
		return invalid
	}
	out.Text = text.String()
	return nil
}
