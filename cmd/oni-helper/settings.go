package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	msg, _ := json.Marshal(browserSettings{Type: "settings", Enabled: root.On && root.Helper.On, Sites: sites})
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
