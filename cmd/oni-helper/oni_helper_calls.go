package main

import (
	"encoding/json"
	"errors"

	"ryoku/oni/internal/gate"
)

// registerCalls serves oni.helper.* on the bus. Every call answers at once:
// runs and readings report on the oni_helper topic. The helper's calls have
// lanes of their own so a slow selection read never holds back the rest of
// Oni, and stop, dismiss and the browser's frequent messages never wait
// behind a read.
func (h *oniHelper) registerCalls(d *daemon) {
	call := func(name, lane string, fn func(raw json.RawMessage) (any, error)) {
		method := "oni.helper." + name
		d.setCallLane(method, lane)
		d.registerCall(method, func(raw json.RawMessage) (any, error) {
			epoch, err := h.access()
			if err != nil {
				return nil, err
			}
			value, err := fn(raw)
			h.mu.Lock()
			current := h.current(epoch)
			h.mu.Unlock()
			// disable everywhere turns the helper off itself
			if !current && name != "disable" {
				return nil, errOniHelperOff
			}
			return value, err
		})
	}
	decode := func(raw json.RawMessage, into any) error {
		if json.Unmarshal(raw, into) != nil {
			return errors.New("Could not read the request")
		}
		return nil
	}
	none := func(err error) (any, error) { return nil, err }

	call("toggle", "helper", func(json.RawMessage) (any, error) { return none(h.toggle()) })
	call("open", "helper", func(json.RawMessage) (any, error) { return none(h.open()) })
	call("summon", "helper", func(json.RawMessage) (any, error) { return none(h.show(true, false)) })
	call("ask", "helper", func(raw json.RawMessage) (any, error) {
		var a struct {
			App     string          `json:"app"`
			Context json.RawMessage `json:"context"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.askApp(a.App, a.Context))
	})
	call("decide", "helper-quick", func(raw json.RawMessage) (any, error) {
		var a struct {
			Plan string `json:"plan"`
			Yes  bool   `json:"yes"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.decide(a.Plan, a.Yes))
	})
	call("undoPlan", "helper-quick", func(raw json.RawMessage) (any, error) {
		var a struct {
			Plan string `json:"plan"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.undoPlan(a.Plan))
	})
	call("lookPlan", "helper-quick", func(raw json.RawMessage) (any, error) {
		var a struct {
			Plan string `json:"plan"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.lookPlan(a.Plan))
	})
	call("openShown", "helper-write", func(raw json.RawMessage) (any, error) {
		var a struct {
			Target string `json:"target"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.openShown(a.Target))
	})
	call("region", "helper", func(raw json.RawMessage) (any, error) {
		var a struct {
			Output string `json:"output"`
			X      int    `json:"x"`
			Y      int    `json:"y"`
			W      int    `json:"w"`
			H      int    `json:"h"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.region(a.Output, a.X, a.Y, a.W, a.H))
	})
	call("pointer", "helper-quick", func(raw json.RawMessage) (any, error) {
		var a struct {
			Output string `json:"output"`
			X      int    `json:"x"`
			Y      int    `json:"y"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.pointer(a.Output, a.X, a.Y))
	})
	call("focus", "helper-quick", func(raw json.RawMessage) (any, error) {
		var a struct {
			Seq  uint64 `json:"seq"`
			Held bool   `json:"held"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return h.pillFocus(a.Seq, a.Held), nil
	})
	call("dismiss", "helper-quick", func(json.RawMessage) (any, error) { h.dismiss(); return nil, nil })
	call("run", "helper-run", func(raw json.RawMessage) (any, error) {
		var a oniHelperRunRequest
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		page, err := h.startRun(a)
		return map[string]int{"page": page}, err
	})
	call("followup", "helper-run", func(raw json.RawMessage) (any, error) {
		var a struct {
			Prompt string `json:"prompt"`
			Model  string `json:"model"`
			Shown  string `json:"shown"`
			Edit   bool   `json:"edit"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		page, err := h.followup(a.Prompt, a.Model, a.Shown, a.Edit)
		return map[string]int{"page": page}, err
	})
	call("regenerate", "helper-run", func(raw json.RawMessage) (any, error) {
		var a struct {
			Model    string `json:"model"`
			Shown    string `json:"shown"`
			Language string `json:"language"`
			Title    string `json:"title"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		page, err := h.regenerate(a.Model, a.Shown, a.Language, a.Title)
		return map[string]int{"page": page}, err
	})
	call("cancel", "helper-quick", func(json.RawMessage) (any, error) { h.cancel(); return nil, nil })
	call("page", "helper-quick", func(raw json.RawMessage) (any, error) {
		var a struct {
			Index int `json:"index"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.setPage(a.Index))
	})
	call("keep", "helper-run", func(raw json.RawMessage) (any, error) {
		var a struct {
			Text string `json:"text"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.keep(a.Text))
	})
	call("saveAction", "helper-run", func(raw json.RawMessage) (any, error) {
		var a struct {
			Title  string `json:"title"`
			Prompt string `json:"prompt"`
			Mode   string `json:"mode"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return h.saveAction(a.Title, a.Prompt, a.Mode)
	})
	call("removeAction", "helper-run", func(raw json.RawMessage) (any, error) {
		var a struct {
			ID string `json:"id"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.removeAction(a.ID))
	})
	call("pin", "helper-run", func(raw json.RawMessage) (any, error) {
		var a struct {
			ID   string `json:"id"`
			Mode string `json:"mode"`
			On   bool   `json:"on"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.pin(a.ID, a.Mode, a.On))
	})
	call("setLanguage", "helper-run", func(raw json.RawMessage) (any, error) {
		var a struct {
			Language string `json:"language"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.setLanguage(a.Language))
	})
	call("setTarget", "helper-run", func(raw json.RawMessage) (any, error) {
		var a gate.Target
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.setTarget(a))
	})
	call("speak", "helper-run", func(raw json.RawMessage) (any, error) {
		var a struct {
			Text  string  `json:"text"`
			Voice string  `json:"voice"`
			Speed float64 `json:"speed"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.speak(a.Text, a.Voice, a.Speed))
	})
	call("speakStop", "helper-quick", func(json.RawMessage) (any, error) { h.speakStopNow(); return nil, nil })
	call("voices", "helper-run", func(json.RawMessage) (any, error) { return h.voices() })
	call("replace", "helper-write", func(raw json.RawMessage) (any, error) {
		var a struct {
			Text string `json:"text"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.writeBack(a.Text, false))
	})
	call("insert", "helper-write", func(raw json.RawMessage) (any, error) {
		var a struct {
			Text string `json:"text"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.writeBack(a.Text, true))
	})
	call("undo", "helper-write", func(json.RawMessage) (any, error) { return none(h.undoWrite()) })
	call("copy", "helper-write", func(raw json.RawMessage) (any, error) {
		var a struct {
			Text  string `json:"text"`
			Quiet bool   `json:"quiet"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.copy(a.Text, a.Quiet))
	})
	call("disable", "helper-run", func(raw json.RawMessage) (any, error) {
		var a struct {
			Scope string `json:"scope"`
		}
		if err := decode(raw, &a); err != nil {
			return nil, err
		}
		return none(h.disable(a.Scope))
	})
	call("refresh", "helper-run", func(json.RawMessage) (any, error) {
		epoch, err := h.access()
		if err == nil {
			h.reloadMenu(epoch)
		}
		return nil, err
	})
	d.setCallLane("oni.helper.browser", "helper-browser")
	d.registerPeerCall("oni.helper.browser", h.browserCall)
}
