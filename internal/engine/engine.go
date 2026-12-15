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

	"ryoku/oni/internal/gate"
	"ryoku/oni/internal/helper"
	"ryoku/oni/internal/helper/speak"
	"ryoku/oni/internal/settings"
	"ryoku/oni/wire"
)

type Engine struct {
	gate    *gate.Gate
	helper  *helper.Service
	speaker *speak.Speaker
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
	h := helper.New(helper.Options{
		Gate: g, Dir: filepath.Join(data, "oni-helper"),
		Settings: func() settings.Helper { return settings.Helper{On: true} },
		Scrub: func(s string) string {
			if key != "" {
				return strings.ReplaceAll(s, key, "[redacted]")
			}
			return s
		},
	})
	return &Engine{gate: g, helper: h, speaker: speak.New(speak.Options{})}
}

func (e *Engine) Close() {
	e.speaker.Close()
	e.helper.Close()
	e.gate.Close()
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
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(args) < 2 || args[0] != "helper" {
		return nil, errRequest
	}
	switch args[1] {
	case "status":
		st := e.helper.Status(ctx)
		if !st.Ready {
			// The legacy settings page is no longer present.
			st.Fix, st.FixAction = "", ""
		} else {
			st.Model, _ = e.gate.Names("")
		}
		return json.Marshal(st)
	case "actions":
		return result(e.helper.Actions())
	case "models":
		models := []map[string]any{{"id": "", "name": "Auto", "group": "auto"}}
		if e.gate.Usable("") == "" {
			model, provider := e.gate.Names("")
			models = append(models, map[string]any{"id": model, "name": model, "group": "chosen", "provider": provider, "local": e.gate.Local()})
		}
		return json.Marshal(models)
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
