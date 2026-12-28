package gate

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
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

// ID is how the model menu names a target. Harness and provider never hold
// a slash, so the first two split it back.
func (t Target) ID() string { return t.Harness + "/" + t.Provider + "/" + t.Model }

func ParseID(id string) Target {
	parts := strings.SplitN(id, "/", 3)
	if len(parts) != 3 {
		return Target{}
	}
	return Target{parts[0], parts[1], parts[2]}
}

// ModelRow is one model Ryoni lets the helper use; Why says why it cannot
// answer now.
type ModelRow struct {
	Target
	Name    string `json:"name"`
	Group   string `json:"group"`
	Default bool   `json:"default"`
	Vision  bool   `json:"vision"`
	Local   bool   `json:"local"`
	Why     string `json:"why"`
}

// Models asks Ryoni's engine for its list. It sends nothing of a selection
// and runs no server; harnesses the gate refuses are left out.
func Models(ctx context.Context) ([]ModelRow, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ryoku-ryoni-engine", "oni-helper", "models")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	var all []ModelRow
	if err != nil || len(out) > 1<<20 || json.Unmarshal(out, &all) != nil {
		return nil, wire.NewError(wire.CodeUnavailable, "Ryoni did not list its models.")
	}
	rows := all[:0]
	for _, row := range all {
		if row.Valid() && len(row.Name) <= 200 && len(row.Why) <= 300 && len(rows) < 200 {
			rows = append(rows, row)
		}
	}
	return rows, nil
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

const (
	noAccount = "Sign in to use Ember"
	noPlan    = "Ember needs a Ryoku Ember plan"
	noCountry = "Ember isn’t available in your country yet."
	noAnswer  = "Could not check Ryoku Ember. Try again."
)

// NoEmber: the person has none, unlike one whose month is used up or whose
// account could not be read.
func NoEmber(why string) bool { return why == noAccount || why == noPlan || why == noCountry }

// Unread: the account did not answer, which says nothing new about it.
func Unread(why string) bool { return why == noAnswer }

// Account keys can exist without a plan. Use the Hub's public status,
// never the key command, to tell whether Ember can take a question.
func (g *Gate) EmberStatus(ctx context.Context) (why, action string) {
	why, action, _ = g.EmberUsage(ctx)
	return why, action
}

// EmberUsage is EmberStatus with what is left of this month. It is empty when
// Ember cannot answer or no one said.
func (g *Gate) EmberUsage(ctx context.Context) (why, action string, left wire.HelperLeft) {
	if (Target{g.harness, g.provider, g.model}) != Ember {
		return "", "", left
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	read := func(out any, args ...string) bool {
		data, err := exec.CommandContext(ctx, "ryoku-hub", args...).Output()
		return err == nil && json.Unmarshal(data, out) == nil
	}
	var usage struct {
		Connected bool
		Active    bool
		Reason    string

		wire.HelperLeft
	}
	usageOK := read(&usage, "account", "ember", "status")
	if usageOK && usage.Connected && usage.Active && !slices.Contains([]string{"limit_reached", "free_asks_used", "free_asks_paused"}, usage.Reason) {
		if a := usage.Asks; a != nil && a.Left >= 0 && a.Left <= a.Limit {
			left.Asks = a
		} else if p := usage.UsedPercent; a == nil && p != nil && *p >= 0 && *p <= 100 {
			left.UsedPercent = p
		}
		return "", "", left
	}
	if usageOK && usage.Connected {
		switch usage.Reason {
		case "limit_reached":
			return "Ember’s usage limit has been reached.", "ember-account", left
		case "free_asks_used":
			// the window words this itself, with the time the next one comes back
			if a := usage.Asks; a != nil && a.Left == 0 && a.Limit > 0 {
				left.Asks = a
			}
			return "You have no free asks left. Get Ryoku Ember, or choose another model.", "ember-plan", left
		case "free_asks_paused":
			return "Free asks are used up for everyone right now. Choose another model.", "", left
		case "unsupported_country":
			return noCountry, "", left
		case "account_on_hold":
			return "This account is on hold. Write to contact@ryoku.dev.", "", left
		case "consent_required":
			return "Accept the current Account terms to use Ember", "ember-account", left
		case "not_entitled":
			return noPlan, "ember-plan", left
		}
	}
	var account struct {
		State string
		Ember struct{ Entitlement *bool }
	}
	if read(&account, "account", "status") {
		if account.State == "signed_out" {
			return noAccount, "ember-sign-in", left
		}
		if account.State == "signed_in" && account.Ember.Entitlement != nil && !*account.Ember.Entitlement {
			return noPlan, "ember-plan", left
		}
	}
	return noAnswer, "", left
}

func (g *Gate) askRyoni(ctx context.Context, c Completion, delta func(string)) (CompletionResult, error) {
	var out CompletionResult
	var tools any
	var step func(wire.HelperStep)
	missing := "Install Ryoni to use this model."
	if c.App != nil {
		tools = map[string]any{"kind": "app", "app": c.App.ID, "context": c.App.Context}
		step, missing = c.Step, "Install Ryoni to use this."
		if step == nil {
			step = func(wire.HelperStep) {}
		}
	}
	raw, err := json.Marshal(struct {
		Target
		Messages []message `json:"messages"`
		Tools    any       `json:"tools,omitempty"`
		Names    bool      `json:"names"`
		Ask      string    `json:"ask,omitempty"`
		Credits  bool      `json:"credits,omitempty"`
	}{Target{g.harness, g.provider, g.model}, encodeMessages(c.Messages), tools, true, c.Ask, c.Asks != nil})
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
	if c.App != nil {
		// a plan still on its way is dropped before the engine goes
		cmd.WaitDelay = 5 * time.Second
	}
	cmd.Stdin = bytes.NewReader(raw)
	reader, writer := io.Pipe()
	cmd.Stdout = writer
	if err := cmd.Start(); err != nil {
		code := wire.CodeUnavailable
		if c.App != nil {
			code = "no-ryoni"
		}
		return out, wire.NewError(code, missing)
	}
	finished := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		writer.Close()
		finished <- err
	}()
	out = CompletionResult{Model: g.model, ModelName: g.model, Provider: g.provider, ProviderName: g.provider}
	text, problem := readRyoni(reader, delta, step, func(from string) {
		out.ModelName, out.ProviderName, _ = strings.Cut(from, " · ")
		if c.From != nil {
			c.From(out.ModelName, out.ProviderName)
		}
	}, c.Asks)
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
	out.Text = text
	return out, nil
}

var frameCode = regexp.MustCompile(`^[a-z][a-z-]{0,31}$`)

// Apps lists the apps that can be asked, from Ryoni's table.
func Apps(ctx context.Context) ([]App, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ryoku-ryoni-engine", "oni-helper", "apps")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	var all []App
	if errors.Is(err, exec.ErrNotFound) {
		return nil, wire.NewError("no-ryoni", "Install Ryoni to use this.")
	}
	if err != nil || len(out) > 1<<20 || json.Unmarshal(out, &all) != nil {
		return nil, wire.NewError(wire.CodeUnavailable, "Update Ryoni to ask apps for things.")
	}
	apps := all[:0]
	for _, app := range all {
		if app.valid() && len(apps) < 64 {
			apps = append(apps, app)
		}
	}
	return apps, nil
}

// App is one row of that table: how to reach an app and what to call it.
type App struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Oni     string   `json:"oni"`
	Window  string   `json:"window"`
	Command []string `json:"command"`
	// NoContext: the command cannot say where the person is yet, so the key leaves it alone.
	NoContext bool `json:"noContext"`
}

var appID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func (a App) valid() bool {
	return appID.MatchString(a.ID) && wire.HelperWords(a.Name, 1, 64) && wire.HelperWords(a.Oni, 0, 64) && wire.HelperWords(a.Window, 0, 200) &&
		len(a.Command) > 0 && len(a.Command) <= 8 && !slices.Contains(a.Command, "")
}

// readRyoni reads the engine's frames. step is nil outside an app's job, where
// only words may come back. from hears who answers, in Ryoni's own words.
func readRyoni(r io.Reader, delta func(string), step func(wire.HelperStep), from func(string), asks func(wire.HelperAsks)) (string, error) {
	// Say what happened. The popup offers another model beside the words,
	// so they never send the person to Ryoni's settings.
	invalid := wire.NewError(wire.CodeUnavailable, "Ryoni sent a reply Oni Helper could not read.")
	var text strings.Builder
	finished, answered := false, false
	in := bufio.NewScanner(io.LimitReader(r, responseLimit+1))
	in.Buffer(nil, 2<<20)
	for in.Scan() {
		var part struct {
			Delta, Error, Code, Tool, From string
			Done                           bool
			Plan                           *wire.HelperPlan
			Show                           *wire.HelperShow
			Credits                        *wire.HelperAsks
		}
		if finished || json.Unmarshal(in.Bytes(), &part) != nil {
			return "", invalid
		}
		if a := part.Credits; a != nil {
			// a number that cannot be right is no reason to lose the answer
			if asks != nil && a.Left >= 0 && a.Left <= a.Limit {
				asks(*a)
			}
			continue
		}
		if part.From != "" {
			// a name that cannot be shown is no reason to lose the answer
			if wire.HelperWords(part.From, 1, 300) {
				from(part.From)
			}
			continue
		}
		if part.Error != "" {
			if len(part.Error) > 300 || strings.IndexFunc(part.Error, unicode.IsControl) >= 0 {
				return "", invalid
			}
			code := wire.CodeUnavailable
			if step != nil && frameCode.MatchString(part.Code) {
				code = part.Code
			}
			return "", wire.NewError(code, part.Error)
		}
		if step != nil && (part.Tool != "" || part.Plan != nil || part.Show != nil) {
			if part.Done || part.Delta != "" || !wire.HelperWords(part.Tool, 0, 64) || part.Plan != nil && !part.Plan.Valid() || part.Show != nil && !part.Show.Valid() {
				return "", invalid
			}
			answered = answered || part.Plan != nil || part.Show != nil
			step(wire.HelperStep{Tool: part.Tool, Plan: part.Plan, Show: part.Show})
			continue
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
	switch {
	case in.Err() != nil:
		return "", invalid
	case !finished:
		return "", wire.NewError(wire.CodeUnavailable, "Ryoni stopped before the answer was complete.")
	case text.Len() == 0 && !answered:
		return "", wire.NewError(wire.CodeUnavailable, "Ryoni sent an empty answer.")
	}
	return text.String(), nil
}
