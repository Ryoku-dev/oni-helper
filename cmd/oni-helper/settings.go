package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"ryoku/oni/internal/gate"
)

// Settings are private to the helper. No legacy desktop settings are changed.
type settingsStore struct {
	mu      sync.Mutex
	path    string
	d       *daemon
	current json.RawMessage
}

func (s *settingsStore) load() error {
	raw, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		raw = []byte(`{"on":true,"helper":{"on":true}}`)
	} else if err != nil {
		return err
	}
	return s.apply(raw, false)
}
func (s *settingsStore) apply(raw []byte, write bool) error {
	var root struct {
		On     bool
		Helper oniHelperSettings
	}
	if json.Unmarshal(raw, &root) != nil {
		return errors.New("invalid Oni Helper settings")
	}
	if write {
		dir := filepath.Dir(s.path)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		f, err := os.CreateTemp(dir, ".settings-*")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		_, err = f.Write(raw)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if err = os.Rename(f.Name(), s.path); err != nil {
			return err
		}
	}
	s.current = raw
	s.d.oniHelper.configure(root.On, raw)
	sites := root.Helper.DisabledSites
	if sites == nil {
		sites = []string{}
	}
	msg, _ := json.Marshal(browserSettings{Type: "settings", Enabled: root.On && root.Helper.On && root.Helper.browserOn(), Sites: sites})
	s.d.browserPrefs.publish(msg)
	return nil
}
func (s *settingsStore) patch(path string, raw json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if path == "oni" {
		return s.apply(raw, true)
	}
	root := map[string]any{}
	if err := json.Unmarshal(s.current, &root); err != nil {
		return err
	}
	node := root
	keys := strings.Split(strings.TrimPrefix(path, "oni."), ".")
	for _, k := range keys[:len(keys)-1] {
		sub, _ := node[k].(map[string]any)
		if sub == nil {
			sub = make(map[string]any)
			node[k] = sub
		}
		node = sub
	}
	node[keys[len(keys)-1]] = raw
	body, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	return s.apply(body, true)
}

// Exclusions have their own read and exact-removal commands. No selection
// history, actions or other settings cross this boundary.
func (s *settingsStore) exclusions(patch json.RawMessage) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var root map[string]json.RawMessage
	if err := json.Unmarshal(s.current, &root); err != nil {
		return nil, err
	}
	node := map[string]json.RawMessage{}
	if raw := root["helper"]; len(raw) != 0 {
		if err := json.Unmarshal(raw, &node); err != nil {
			return nil, err
		}
	}
	out := struct {
		Sites []string `json:"sites"`
		Apps  []string `json:"apps"`
	}{Sites: []string{}, Apps: []string{}}
	for key, list := range map[string]*[]string{"disabledSites": &out.Sites, "disabledApps": &out.Apps} {
		if raw := node[key]; len(raw) != 0 {
			if err := json.Unmarshal(raw, list); err != nil {
				return nil, err
			}
		}
	}
	if patch == nil {
		return out, nil
	}
	var edit struct{ Kind, Value string }
	dec := json.NewDecoder(bytes.NewReader(patch))
	dec.DisallowUnknownFields()
	if !json.Valid(patch) || dec.Decode(&edit) != nil || edit.Value == "" || len(edit.Value) > 4096 {
		return nil, errors.New("Choose an existing site or app exclusion")
	}
	var key string
	var list *[]string
	switch edit.Kind {
	case "sites":
		key, list = "disabledSites", &out.Sites
	case "apps":
		key, list = "disabledApps", &out.Apps
	default:
		return nil, errors.New("Choose an existing site or app exclusion")
	}
	if !slices.Contains(*list, edit.Value) {
		return out, nil
	}
	*list = slices.DeleteFunc(*list, func(value string) bool { return value == edit.Value })
	node[key], _ = json.Marshal(*list)
	root["helper"], _ = json.Marshal(node)
	raw, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}
	return out, s.apply(raw, true)
}

// Only these preferences cross the Ryoni model and switch boundary.
type preferences struct {
	Enabled    bool   `json:"enabled"`
	Browser    bool   `json:"browser"`
	Harness    string `json:"harness"`
	Provider   string `json:"provider"`
	Model      string `json:"model"`
	Configured bool   `json:"configured"`
	Voice      string `json:"voice,omitempty"`
}

func (s *settingsStore) preferences(patch json.RawMessage) (preferences, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var prefs preferences
	if patch != nil {
		var edit struct {
			Enabled *bool `json:"enabled"`
			Browser *bool `json:"browser"`
			gate.Target
		}
		invalid := errors.New("Choose a harness and model together, or change a helper switch")
		dec := json.NewDecoder(bytes.NewReader(patch))
		dec.DisallowUnknownFields()
		if len(patch) > 4096 || !json.Valid(patch) || dec.Decode(&edit) != nil {
			return prefs, invalid
		}
		var root map[string]any
		if err := json.Unmarshal(s.current, &root); err != nil {
			return prefs, err
		}
		helper, _ := root["helper"].(map[string]any)
		if helper == nil {
			helper = map[string]any{}
			root["helper"] = helper
		}
		if edit.Enabled != nil {
			helper["on"] = *edit.Enabled
			if *edit.Enabled {
				root["on"] = true
			}
		}
		if edit.Browser != nil {
			helper["browser"] = *edit.Browser
		}
		if edit.Target != (gate.Target{}) {
			if !edit.Valid() {
				return prefs, invalid
			}
			helper["target"] = edit.Target
			delete(helper, "model")
		} else if edit.Enabled == nil && edit.Browser == nil {
			return prefs, invalid
		}
		data, err := json.MarshalIndent(root, "", "  ")
		if err != nil {
			return prefs, err
		}
		if err = s.apply(data, true); err != nil {
			return prefs, err
		}
	}
	h := s.d.oniHelper
	h.mu.Lock()
	defer h.mu.Unlock()
	t := gate.Effective(h.settings.Target)
	prefs = preferences{Enabled: h.on, Browser: h.settings.browserOn(), Harness: t.Harness, Provider: t.Provider, Model: t.Model, Configured: t.Valid(), Voice: h.settings.TTS.Voice}
	if prefs.Harness == "" {
		prefs.Harness = "pi"
	}
	return prefs, nil
}
