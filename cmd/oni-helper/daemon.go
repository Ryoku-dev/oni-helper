package main

import (
	"encoding/json"
	"errors"
	"ryoku/oni/internal/wm"
	"sync"
)

type callHandler func(json.RawMessage) (any, error)
type peerHandler func(int, json.RawMessage) (any, error)
type daemon struct {
	oniHelper    *oniHelper
	engine       helperEngine
	settings     *settingsStore
	browserPrefs *stateTopic
	calls        map[string]callHandler
	browserCall  peerHandler
	lanes        map[string]*sync.Mutex
	wmMu         sync.Mutex
	wmOutputs    []wm.Output
	hasPointer   bool
}

func (d *daemon) init(path string) error {
	d.calls = make(map[string]callHandler)
	d.lanes = make(map[string]*sync.Mutex)
	d.browserPrefs = newTopic(false)
	d.startOniHelper()
	d.settings = &settingsStore{path: path, d: d}
	return d.settings.load()
}

func (d *daemon) registerCall(method string, fn callHandler) { d.calls[method] = fn }
func (d *daemon) registerPeerCall(method string, fn peerHandler) {
	d.browserCall = fn
	d.calls[method] = func(json.RawMessage) (any, error) { return nil, errors.New("browser host required") }
}
func (d *daemon) setCallLane(method, lane string) {
	if d.lanes[lane] == nil {
		d.lanes[lane] = new(sync.Mutex)
	}
	d.lanes[method] = d.lanes[lane]
}

// UI updates are snapshots. A slow renderer only needs the most recent one.
// Browser commands are ordered events and must never be replayed on reconnect.
type subscription struct{ frames chan json.RawMessage }
type stateTopic struct {
	mu     sync.Mutex
	last   json.RawMessage
	events bool
	subs   map[*subscription]bool
}

func newTopic(events bool) *stateTopic {
	return &stateTopic{events: events, subs: make(map[*subscription]bool)}
}
func (t *stateTopic) subscribe() *subscription {
	t.mu.Lock()
	defer t.mu.Unlock()
	size := 1
	if t.events {
		size = 32
	}
	s := &subscription{make(chan json.RawMessage, size)}
	t.subs[s] = true
	if t.last != nil {
		s.frames <- t.last
	}
	return s
}
func (t *stateTopic) unsubscribe(s *subscription) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.subs, s)
}
func (t *stateTopic) publish(raw json.RawMessage) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.events {
		t.last = raw
	}
	for sub := range t.subs {
		select {
		case sub.frames <- raw:
		default:
			if t.events {
				// A stalled native host must reconnect. Never retry a page write.
				delete(t.subs, sub)
				close(sub.frames)
			} else {
				select {
				case <-sub.frames:
				default:
				}
				sub.frames <- raw
			}
		}
	}
}
