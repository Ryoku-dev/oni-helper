package helper

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"ryoku/oni/internal/gate"
	"ryoku/oni/internal/llm"
	"ryoku/oni/internal/settings"
	"ryoku/oni/wire"
)

// Bounds of the threads kept in memory.
const (
	threadsMax  = 32
	threadTurns = 24
	threadIdle  = 2 * time.Hour
	runsMax     = 4
)

// thread is one helper conversation: the first action on a selection and
// its follow-ups. It lives in memory for this session.
type thread struct {
	id      string
	action  wire.HelperAction
	text    string
	context wire.HelperContext
	model   string // the model asked for, "" is Auto
	class   string
	// messages are the system rule then user and assistant turns; the
	// last user turn may be unanswered.
	messages []llm.Message
	// ask is the last question's id and answered whether its answer finished:
	// only a Retry of an unfinished one is the same ask. Kept in memory only.
	ask      string
	answered bool
	running  string // the run in progress, "" for none
	last     string // the newest run
	answer   string // the newest answer
	used     time.Time
	// app is set for a job in an app: no system rule of Oni's, no fences.
	app *wire.HelperApp
	// notes are what became of a plan before its answer had ended.
	notes []string
}

// ruled is how many messages stand before the first question.
func (t *thread) ruled() int {
	if t.app != nil {
		return 0
	}
	return 1
}

// run is one answer in progress.
type run struct {
	id     string
	thread string
	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	watch  func(wire.HelperEvent)
}

// Run starts an answer and returns its id at once; the answer streams on
// TopicHelper, and to watch too when it is given. done closes when the run
// ends.
func (s *Service) Run(args wire.HelperRunArgs, watch func(wire.HelperEvent)) (wire.HelperRunResult, <-chan struct{}, error) {
	set := s.settings()
	if !set.On {
		return wire.HelperRunResult{}, nil, off()
	}
	if len(args.Text) > TextMax || len(args.Prompt) > PromptMax {
		return wire.HelperRunResult{}, nil, wire.NewError(wire.CodeTooLarge, "The selected text is too long for Oni Helper. Select less and try again.")
	}
	if !utf8.ValidString(args.Text) || !utf8.ValidString(args.Prompt) {
		return wire.HelperRunResult{}, nil, wire.NewError(wire.CodeInvalid, "The selected text is not valid text.")
	}
	images, err := checkImages(args.Images)
	if err != nil {
		return wire.HelperRunResult{}, nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked()
	if len(s.runs) >= runsMax {
		return wire.HelperRunResult{}, nil, wire.NewError(wire.CodeBusy, "Oni Helper is answering too many things at once. Wait for one to finish.")
	}
	var t *thread
	var model string
	// before is the thread as it was, put back when the run is refused
	var before []llm.Message
	if args.Thread == "" {
		t, err = s.newThreadLocked(args, images, set)
		if err != nil {
			return wire.HelperRunResult{}, nil, err
		}
	} else {
		t = s.threads[args.Thread]
		if t == nil {
			return wire.HelperRunResult{}, nil, wire.NewError(wire.CodeNotFound, "This answer is no longer kept. Start again from the selection.")
		}
		if t.running != "" {
			return wire.HelperRunResult{}, nil, wire.NewError(wire.CodeBusy, "Oni Helper is still answering. Wait for it or stop it.")
		}
		before = slices.Clone(t.messages)
		if err := t.next(args, images); err != nil {
			t.messages = before
			return wire.HelperRunResult{}, nil, err
		}
	}
	model = t.model
	if m := strings.TrimSpace(args.Model); m != "" {
		model = m
	}
	if why, fix, _ := s.blocked(set, model); why != "" {
		if args.Thread == "" {
			s.dropLocked(t.id)
		} else {
			t.messages = before
		}
		return wire.HelperRunResult{}, nil, wire.NewError(wire.CodeUnavailable, why+" "+fix)
	}
	r := &run{id: newID(), thread: t.id, done: make(chan struct{}), watch: watch}
	ctx, cancel := context.WithCancel(s.ctx)
	r.cancel = cancel
	s.runs[r.id] = r
	t.running, t.last, t.used = r.id, r.id, s.o.Now()
	if !args.Regenerate || t.answered || t.ask == "" {
		t.ask = askID()
	}
	t.answered = false
	s.touchLocked(t.id)
	req := gate.Completion{
		Model: model, Class: t.class, Messages: slices.Clone(t.messages), Conversation: "helper-" + t.id, Ask: t.ask,
	}
	if t.action.ID == wire.HelperActionTranslate {
		if lang := threadLanguage(args, set); lang != "" && s.o.UsedLanguage != nil {
			defer func() { go s.o.UsedLanguage(lang) }()
		}
	}
	req.App = t.app
	s.wg.Add(1)
	go s.answer(ctx, r, req)
	return wire.HelperRunResult{Run: r.id, Thread: t.id}, r.done, nil
}

// askID is a random UUID, version 4.
func askID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// threadLanguage is the language a translation runs in.
func threadLanguage(args wire.HelperRunArgs, set settings.Helper) string {
	if args.Thread != "" {
		return ""
	}
	return language(args.Language, set.Languages)
}

// newThreadLocked builds the first turn of a thread from its action.
func (s *Service) newThreadLocked(args wire.HelperRunArgs, images []llm.Image, set settings.Helper) (*thread, error) {
	if args.App != nil {
		return s.newJobLocked(args, set)
	}
	id := strings.TrimSpace(args.Action)
	prompt := strings.TrimSpace(args.Prompt)
	if id == "" && prompt != "" {
		id = wire.HelperActionAsk
	}
	action, ok := builtin(id)
	if !ok {
		saved, err := s.savedAction(id)
		if err != nil {
			return nil, err
		}
		action = saved
	}
	text := args.Text
	if action.ID == wire.HelperActionAsk && prompt == "" {
		return nil, wire.NewError(wire.CodeInvalid, "Type a question first.")
	}
	// a typed question stands on its own (the composer opened with nothing
	// selected); every other action works on text or a picture
	if strings.TrimSpace(text) == "" && len(images) == 0 && action.ID != wire.HelperActionAsk {
		return nil, wire.NewError(wire.CodeInvalid, "Select some text first, or copy it, and try again.")
	}
	t := &thread{id: newID(), action: action, text: text, context: args.Context, used: s.o.Now(), class: action.Class}
	t.model = set.ModelQuick
	if action.ID == wire.HelperActionAsk {
		t.model = set.ModelAsk
	}
	if t.class == "" {
		t.class = wire.HelperClassStandard
	}
	lang := language(args.Language, set.Languages)
	tn, ok := tone(args.Tone)
	if !ok {
		return nil, wire.NewError(wire.CodeInvalid, "Choose one of the tones Oni Helper offers.")
	}
	if action.Kind == wire.HelperKindBuiltin {
		action = overridden(action, set.Prompts)
		t.action = action
	}
	tmpl := action.Prompt
	// a single word gets the dictionary entry the word card reads, unless
	// the person rewrote the translation prompt
	if action.ID == wire.HelperActionTranslate && action.Override == "" && dictionaryWord(text) {
		tmpl = dictionaryPrompt
	}
	// Oni's rules come first as the system message, then the action with
	// the fenced material, then the person's own rules
	f := newFence()
	user := render(tmpl, f, text, args.Context, lang, tn, prompt)
	if pref := preferences(set.Rules); pref != "" {
		user += "\n\n" + pref
	}
	t.messages = []llm.Message{
		{Role: llm.RoleSystem, Content: f.system()},
		{Role: llm.RoleUser, Content: user, Images: images},
	}
	s.keepLocked(t)
	return t, nil
}

func (s *Service) keepLocked(t *thread) {
	s.threads[t.id] = t
	s.order = append(s.order, t.id)
	for len(s.order) > threadsMax {
		s.dropLocked(s.order[0])
	}
}

// newJobLocked starts a thread that asks an app: the question as typed, and
// the app's tools. Ryoni writes the system rule.
func (s *Service) newJobLocked(args wire.HelperRunArgs, set settings.Helper) (*thread, error) {
	prompt := strings.TrimSpace(args.Prompt)
	if prompt == "" {
		return nil, wire.NewError(wire.CodeInvalid, "Type what you want first.")
	}
	t := &thread{id: newID(), action: askAction, app: args.App, used: s.o.Now(), class: wire.HelperClassStandard, model: set.ModelAsk,
		messages: []llm.Message{{Role: llm.RoleUser, Content: prompt}}}
	s.keepLocked(t)
	return t, nil
}

// Note adds what became of a plan to the answer that proposed it, so the next
// question's model knows.
func (s *Service) Note(id, line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.threads[id]
	if t == nil || t.app == nil {
		return
	}
	// a yes or no can come while the run is still ending: keep it for the answer
	if t.running != "" {
		t.notes = append(t.notes, line)
	} else if n := len(t.messages); t.messages[n-1].Role == llm.RoleAssistant {
		t.messages[n-1].Content += "\n" + line
	}
}

// next adds a follow-up, takes back the last answer for a regenerate, or
// replaces the last question and its answer for an edit.
func (t *thread) next(args wire.HelperRunArgs, images []llm.Image) error {
	if args.Regenerate {
		if n := len(t.messages); n > t.ruled()+1 && t.messages[n-1].Role == llm.RoleAssistant {
			t.messages = t.messages[:n-1]
		}
		return nil
	}
	prompt := strings.TrimSpace(args.Prompt)
	if prompt == "" {
		return wire.NewError(wire.CodeInvalid, "Type a follow-up question first.")
	}
	if args.Edit {
		if n := len(t.messages); t.messages[n-1].Role == llm.RoleAssistant {
			t.messages = t.messages[:n-1]
		}
		// the first question is the action on the selection, not words
		// the person typed, so it is asked again as a new thread instead
		if len(t.messages) <= t.ruled()+1 {
			return wire.NewError(wire.CodeInvalid, "Ask it again as a new question.")
		}
		t.messages = t.messages[:len(t.messages)-1]
	}
	if len(t.messages) >= t.ruled()+2*threadTurns {
		return wire.NewError(wire.CodeTooLarge, "This thread is long. Start a new question.")
	}
	// a follow-up after a failed answer replaces the unanswered question
	if t.messages[len(t.messages)-1].Role == llm.RoleUser && len(t.messages) > t.ruled()+1 {
		t.messages = t.messages[:len(t.messages)-1]
	}
	t.messages = append(t.messages, llm.Message{Role: llm.RoleUser, Content: prompt, Images: images})
	return nil
}

// answer streams one completion, gathering deltas into events at most
// every Flush, and ends the run.
func (s *Service) answer(ctx context.Context, r *run, req gate.Completion) {
	defer s.wg.Done()
	defer r.cancel()
	label := req.Model
	if label == "" {
		label = "Auto"
	}
	name, provider := s.o.Gate.Names(req.Model)
	s.emit(r, wire.HelperEvent{Kind: wire.HelperEventStart, Model: label, ModelName: name, ProviderName: provider})

	var mu sync.Mutex
	var pending strings.Builder
	flush := func() {
		mu.Lock()
		text := pending.String()
		pending.Reset()
		mu.Unlock()
		if text != "" {
			s.emit(r, wire.HelperEvent{Kind: wire.HelperEventDelta, Text: text})
		}
	}
	tick := time.NewTicker(s.o.Flush)
	stopTick := make(chan struct{})
	ticking := make(chan struct{})
	go func() {
		defer close(ticking)
		for {
			select {
			case <-tick.C:
				flush()
			case <-stopTick:
				return
			}
		}
	}()
	// what the job showed goes into the thread, as an answer may be only that
	var shown []string
	if req.App != nil {
		req.Step = func(step wire.HelperStep) {
			flush()
			switch {
			case step.Plan != nil:
				shown = append(shown, "[Plan shown: "+step.Plan.Title+"]")
				s.emit(r, wire.HelperEvent{Kind: wire.HelperEventPlan, Plan: step.Plan})
			case step.Show != nil:
				shown = append(shown, "[Shown: "+step.Show.Title+"]")
				s.emit(r, wire.HelperEvent{Kind: wire.HelperEventShow, Show: step.Show})
			case step.Tool != "":
				s.emit(r, wire.HelperEvent{Kind: wire.HelperEventTool, Text: step.Tool})
			}
		}
	}
	req.From = func(name, provider string) {
		flush()
		s.emit(r, wire.HelperEvent{Kind: wire.HelperEventStart, Model: label, ModelName: name, ProviderName: provider})
	}
	req.Asks = func(asks wire.HelperAsks) {
		flush()
		s.emit(r, wire.HelperEvent{Kind: wire.HelperEventCredits, Asks: &asks})
	}
	res, err := s.o.Gate.Complete(ctx, req, func(d string) {
		mu.Lock()
		pending.WriteString(d)
		mu.Unlock()
	})
	tick.Stop()
	close(stopTick)
	<-ticking
	flush()

	s.mu.Lock()
	t := s.threads[r.thread]
	if t != nil && t.running == r.id {
		t.running, t.answered = "", err == nil
		// what the person decided is remembered even when the run then failed
		if err == nil || len(t.notes) > 0 {
			content := strings.TrimSpace(strings.Join(slices.Concat([]string{res.Text}, shown, t.notes), "\n"))
			t.messages = append(t.messages, llm.Message{Role: llm.RoleAssistant, Content: content})
			if err == nil {
				t.answer = res.Text
			}
			t.notes = nil
		}
	}
	delete(s.runs, r.id)
	s.mu.Unlock()

	switch {
	case err == nil:
		s.emit(r, wire.HelperEvent{Kind: wire.HelperEventDone, Text: res.Text, Model: res.Model, Provider: res.Provider,
			ModelName: res.ModelName, ProviderName: res.ProviderName, Tokens: res.Input + res.Output})
	case ctx.Err() != nil || wire.CodeOf(err) == wire.CodeCancelled:
		s.emit(r, wire.HelperEvent{Kind: wire.HelperEventError, Error: "Stopped.", Code: wire.CodeCancelled})
	default:
		s.emit(r, wire.HelperEvent{Kind: wire.HelperEventError, Error: sentenceOf(err), Code: codeOf(err)})
	}
	close(r.done)
}

func sentenceOf(err error) string {
	var we *wire.Error
	if errors.As(err, &we) && we.Message != "" {
		return we.Message
	}
	return "Oni Helper could not get an answer."
}

func codeOf(err error) string {
	if c := wire.CodeOf(err); c != "" {
		return c
	}
	return wire.CodeUnavailable
}

// emit stamps an event with its run and thread and sends it.
func (s *Service) emit(r *run, ev wire.HelperEvent) {
	ev.Run, ev.Thread = r.id, r.thread
	s.o.Publish(wire.TopicHelper, ev)
	if r.watch != nil {
		r.mu.Lock()
		r.watch(ev)
		r.mu.Unlock()
	}
}

// Cancel stops a run; a run already over is already stopped.
func (s *Service) Cancel(id string) error {
	s.mu.Lock()
	r := s.runs[id]
	s.mu.Unlock()
	if r == nil {
		return nil
	}
	r.cancel()
	return nil
}

// expireLocked forgets threads nobody used for a while.
func (s *Service) expireLocked() {
	now := s.o.Now()
	for _, id := range slices.Clone(s.order) {
		if t := s.threads[id]; t != nil && t.running == "" && now.Sub(t.used) > threadIdle {
			s.dropLocked(id)
		}
	}
}

func (s *Service) dropLocked(id string) {
	if t := s.threads[id]; t != nil && t.running != "" {
		if r := s.runs[t.running]; r != nil {
			r.cancel()
		}
	}
	delete(s.threads, id)
	s.order = slices.DeleteFunc(s.order, func(o string) bool { return o == id })
}

func (s *Service) touchLocked(id string) {
	s.order = slices.DeleteFunc(s.order, func(o string) bool { return o == id })
	s.order = append(s.order, id)
}

// checkImages bounds the pictures of a run.
func checkImages(in []wire.HelperImage) ([]llm.Image, error) {
	if len(in) > wire.HelperImagesMax {
		return nil, wire.NewError(wire.CodeTooLarge, "Oni Helper takes one picture at a time.")
	}
	var out []llm.Image
	for _, img := range in {
		if img.Mime != "image/png" && img.Mime != "image/jpeg" {
			return nil, wire.NewError(wire.CodeInvalid, "Oni Helper reads PNG and JPEG pictures.")
		}
		if len(img.Data) == 0 || len(img.Data) > wire.HelperImageMax {
			return nil, wire.NewError(wire.CodeTooLarge, "The picture is too large for Oni Helper.")
		}
		out = append(out, llm.Image{Mime: img.Mime, Data: img.Data})
	}
	return out, nil
}
