package gate

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"

	"ryoku/oni/wire"
)

// Target is a model from one harness's authenticated catalogue. Never
// substitute another harness or fall back to a server on a provider error.
type Target struct {
	Harness  string `json:"harness"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// Match the identifiers admitted by Ryoni's ephemeral RPC runner.
var providerID = regexp.MustCompile(`^\w[\w.-]{0,127}$`)
var modelID = regexp.MustCompile(`^\w[\w.\-:@/+\[\]]{0,255}$`)

func (t Target) Valid() bool {
	return (t.Harness == "ryoni" || t.Harness == "pi" || t.Harness == "omp") && providerID.MatchString(t.Provider) && modelID.MatchString(t.Model)
}

// Ember is the default: one Ryoku Ember plan, no keys to paste. A model the
// person picks in Ryoni wins, and so does a local ONI_HELPER_MODEL.
var Ember = Target{Harness: "ryoni", Provider: "ember", Model: "ember"}

// Effective is the target asks go to: the saved one, else Ember, else none
// when ONI_HELPER_MODEL names a local server.
func Effective(t Target) Target {
	if t != (Target{}) || os.Getenv("ONI_HELPER_MODEL") != "" {
		return t
	}
	return Ember
}

func Ryoni(t Target) *Gate {
	g := &Gate{harness: t.Harness, model: t.Model, provider: t.Provider}
	if !t.Valid() {
		g.problem = "Choose a harness and model in Ryoni."
	}
	return g
}

func (g *Gate) askRyoni(ctx context.Context, c Completion, delta func(string)) (CompletionResult, error) {
	var out CompletionResult
	raw, err := json.Marshal(struct {
		Target
		Messages []message `json:"messages"`
	}{Target{g.harness, g.provider, g.model}, encodeMessages(c.Messages)})
	if err != nil || len(raw) > 16<<20 {
		return out, wire.NewError(wire.CodeTooLarge, "The question is too large for Ryoni.")
	}

	// Only stdin sees the question. Give the engine time to stop its RPC
	// child, then reap the group even if a descendant holds stdout open.
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ryoku-ryoni-engine", "oni-helper")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = time.Second
	cmd.Stdin = bytes.NewReader(raw)
	reader, writer := io.Pipe()
	cmd.Stdout = writer
	if err := cmd.Start(); err != nil {
		return out, wire.NewError(wire.CodeUnavailable, "Install Ryoni to use this model.")
	}
	finished := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		writer.Close()
		finished <- err
	}()
	text, problem := readRyoni(reader, delta)
	reader.Close()
	if problem != nil && ctx.Err() == nil {
		cancel()
	}
	waitErr := <-finished
	if parent.Err() != nil {
		return out, parent.Err()
	}
	if problem != nil {
		return out, problem
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	if waitErr != nil {
		return out, wire.NewError(wire.CodeUnavailable, "Ryoni stopped before the answer was complete.")
	}
	return CompletionResult{Text: text, Model: g.model, ModelName: g.model, Provider: g.provider, ProviderName: g.provider}, nil
}

func readRyoni(r io.Reader, delta func(string)) (string, error) {
	invalid := wire.NewError(wire.CodeUnavailable, "Ryoni did not return a complete answer. Check your model in Ryoni settings.")
	var text strings.Builder
	finished := false
	in := bufio.NewScanner(io.LimitReader(r, responseLimit+1))
	in.Buffer(nil, 2<<20)
	for in.Scan() {
		var part struct {
			Delta, Error string
			Done         bool
		}
		if finished || json.Unmarshal(in.Bytes(), &part) != nil {
			return "", invalid
		}
		if part.Error != "" {
			if len(part.Error) > 300 || strings.IndexFunc(part.Error, unicode.IsControl) >= 0 {
				return "", invalid
			}
			return "", wire.NewError(wire.CodeUnavailable, part.Error)
		}
		if part.Done == (part.Delta != "") {
			return "", invalid
		}
		if part.Done {
			finished = true
			continue
		}
		if text.Len()+len(part.Delta) > answerLimit {
			return "", wire.NewError(wire.CodeTooLarge, "The answer is too long for Oni Helper.")
		}
		text.WriteString(part.Delta)
		delta(part.Delta)
	}
	if in.Err() != nil || !finished || text.Len() == 0 {
		return "", invalid
	}
	return text.String(), nil
}
