// Package engine owns the standalone assistant's conversations and local
// speech. It exposes the existing helper JSON contract without running onid.
package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"ryoku/oni/internal/gate"
	"ryoku/oni/internal/helper"
	"ryoku/oni/internal/helper/speak"
	"ryoku/oni/internal/settings"
	"ryoku/oni/wire"
)

type session struct {
	gate   *gate.Gate
	target gate.Target // empty for a server named by ONI_HELPER_MODEL
}

type Engine struct {
	current    atomic.Pointer[session]
	listed     atomic.Pointer[map[gate.Target]string] // the last model list, by name
	helper     *helper.Service
	standalone *gate.Gate
	speaker    *speak.Speaker
}

// New starts no programs and sends no requests. Actions and excerpts are
// only saved when explicitly requested. Conversation history stays in RAM.
func New() *Engine {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, _ := os.UserHomeDir()
		data = filepath.Join(home, ".local", "share")
	}
	key := os.Getenv("ONI_HELPER_API_KEY")
	g := gate.Open(gate.Options{
		Model:       os.Getenv("ONI_HELPER_MODEL"),
		BaseURL:     os.Getenv("ONI_HELPER_BASE_URL"),
		APIKey:      key,
		AllowRemote: os.Getenv("ONI_HELPER_ALLOW_REMOTE") == "1",
	})
	e := &Engine{standalone: g, speaker: speak.New(speak.Options{})}
	e.SetTarget(gate.Target{})
	e.helper = helper.New(helper.Options{
		Gate:     router{e},
		Dir:      filepath.Join(data, "oni-helper"),
		Settings: func() settings.Helper { return settings.Helper{On: true} },
		Scrub: func(s string) string {
			if key != "" {
				return strings.ReplaceAll(s, key, "[redacted]")
			}
			return s
		},
	})
	return e
}

// SetTarget changes the model later runs use. Open threads stay: their
// next turn goes to the new model, as the person chose.
func (e *Engine) SetTarget(t gate.Target) {
	g := e.standalone
	if t = gate.Effective(t); t != (gate.Target{}) {
		g = gate.Ryoni(t)
	}
	e.current.Store(&session{gate: g, target: t})
}

func (e *Engine) Close() {
	e.speaker.Close()
	e.helper.Close()
	e.standalone.Close()
}

// route is the gate one run asks: "" is the chosen model, an id is one row
// of the last model list (Ember is always offered). Anything else is refused.
func (e *Engine) route(model string) (*gate.Gate, string, string) {
	s := e.current.Load()
	t := gate.ParseID(model)
	if model == "" || t == s.target {
		name, _ := s.gate.Names("")
		if listed := e.listed.Load(); listed != nil && (*listed)[s.target] != "" {
			name = (*listed)[s.target]
		}
		return s.gate, name, ""
	}
	listed := e.listed.Load()
	name := ""
	if listed != nil {
		name = (*listed)[t]
	}
	if !t.Valid() || name == "" && t != gate.Ember {
		return nil, "", "This model is not in Oni Helper's list."
	}
	if name == "" {
		name = "Ryoku Ember"
	}
	return gate.Ryoni(t), name, ""
}

// router hands each helper run the gate its model names.
type router struct{ e *Engine }

func (r router) Status() wire.GateStatus { return wire.GateStatus{On: true} }

func (r router) Usable(model string) string {
	g, _, why := r.e.route(model)
	if why != "" {
		return why
	}
	return g.Usable("")
}

func (r router) Names(model string) (string, string) {
	g, name, why := r.e.route(model)
	if why != "" {
		return model, ""
	}
	_, provider := g.Names("")
	return name, provider
}

func (r router) Complete(ctx context.Context, c gate.Completion, delta func(string)) (gate.CompletionResult, error) {
	g, name, why := r.e.route(c.Model)
	if why != "" {
		return gate.CompletionResult{}, wire.NewError(wire.CodeUnavailable, why)
	}
	c.Model = ""
	res, err := g.Complete(ctx, c, delta)
	// the answer is labelled with the name the menu showed, unless Ryoni said who gave it
	if name != "" && res.ModelName == res.Model {
		res.ModelName = name
	}
	return res, err
}

var errRequest = errors.New("Invalid Oni Helper request.")

func result(v any, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// Call handles the menus and explicitly saved local data.
func (e *Engine) Call(ctx context.Context, stdin []byte, args ...string) ([]byte, error) {
	session := e.current.Load()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(args) < 2 || args[0] != "helper" {
		return nil, errRequest
	}
	switch args[1] {
	case "status":
		st := e.helper.Status(ctx)
		if st.Ready {
			st.Model, _ = session.gate.Names("")
			st.Why, st.FixAction, st.HelperLeft = session.gate.EmberUsage(ctx)
			st.Ready = st.Why == ""
		} else {
			st.Fix, st.FixAction = "", ""
		}
		return json.Marshal(st)
	case "apps":
		return result(gate.Apps(ctx))
	case "note":
		if len(args) == 3 {
			e.helper.Note(args[2], string(stdin))
			return nil, nil
		}
	case "actions":
		return result(e.helper.Actions())
	case "models":
		return json.Marshal(e.models(ctx, session))
	case "keep":
		var a wire.HelperKeepArgs
		if json.Unmarshal(stdin, &a) != nil {
			return nil, errRequest
		}
		return result(e.helper.Keep(a))
	case "excerpts":
		return result(e.helper.Excerpts())
	case "action":
		if len(args) == 3 && args[2] == "save" {
			var a wire.HelperActionSaveArgs
			if json.Unmarshal(stdin, &a) != nil {
				return nil, errRequest
			}
			return result(e.helper.SaveAction(a))
		}
		if len(args) == 4 && args[2] == "remove" {
			return result(struct{}{}, e.helper.RemoveAction(args[3]))
		}
	case "continue":
		if len(args) == 3 {
			return result(e.helper.Continue(args[2]))
		}
	case "voices":
		v := e.speaker.Voices(ctx)
		local := v.Voices[:0]
		for _, voice := range v.Voices {
			if voice.Engine == wire.HelperEnginePiper {
				local = append(local, voice)
			}
		}
		v.Voices = local
		return json.Marshal(v)
	}
	return nil, errRequest
}

// models is Ryoni's list with Ember's real state. Without Ryoni it is the
// current model alone, as the helper can still answer on it.
func (e *Engine) models(ctx context.Context, session *session) []map[string]any {
	out := []map[string]any{}
	current := func() {
		if session.gate.Usable("") == "" {
			model, provider := session.gate.Names("")
			id := ""
			if session.target.Valid() {
				id = session.target.ID()
			}
			why, action := session.gate.EmberStatus(ctx)
			out = append(out, map[string]any{"id": id, "name": model, "group": "chosen", "provider": provider, "local": session.gate.Local(), "why": why, "action": action})
		}
	}
	rows, err := gate.Models(ctx)
	if err != nil {
		current()
		return out
	}
	listed := map[gate.Target]string{}
	for _, row := range rows {
		listed[row.Target] = row.Name
		action := ""
		if row.Target == gate.Ember {
			if why, fix := gate.Ryoni(gate.Ember).EmberStatus(ctx); why != "" {
				row.Why, action = why, fix
			}
		}
		out = append(out, map[string]any{"id": row.ID(), "harness": row.Harness, "provider": row.Provider, "model": row.Model, "name": row.Name,
			"group": row.Group, "default": row.Default, "vision": row.Vision, "local": row.Local, "why": row.Why, "action": action})
	}
	e.listed.Store(&listed)
	// a server named by ONI_HELPER_MODEL, or a model Ryoni no longer lists
	if _, ok := listed[session.target]; !ok {
		current()
	}
	return out
}

// Stream emits one JSON object per event. It waits for callbacks to finish
// even after cancellation so the caller can safely release its window.
func (e *Engine) Stream(ctx context.Context, stdin []byte, emit func([]byte), args ...string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(args) < 2 || args[0] != "helper" || emit == nil {
		return errRequest
	}
	send := func(v any) { data, _ := json.Marshal(v); emit(data) }
	var done <-chan struct{}
	var stop func()
	switch args[1] {
	case "run":
		var a wire.HelperRunArgs
		if json.Unmarshal(stdin, &a) != nil {
			return errRequest
		}
		res, finished, err := e.helper.Run(a, func(ev wire.HelperEvent) { send(ev) })
		if err != nil {
			return err
		}
		done = finished
		stop = func() { e.helper.Cancel(res.Run) }
	case "speak":
		var a wire.HelperSpeakArgs
		if json.Unmarshal(stdin, &a) != nil {
			return errRequest
		}
		if a.Voice != "" && !strings.HasPrefix(a.Voice, "piper:") {
			return errors.New("Select an installed Piper voice.")
		}
		run, finished, err := e.speaker.Speak(a, func(ev wire.HelperSpeakEvent) { send(ev) })
		if err != nil {
			return err
		}
		done = finished
		stop = func() { e.speaker.Stop(run) }
	default:
		return errRequest
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		stop()
		<-done
		return ctx.Err()
	}
}
