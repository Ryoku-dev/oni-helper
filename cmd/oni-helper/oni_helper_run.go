package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"strings"
	"time"
	"unicode/utf8"

	"ryoku/oni/internal/gate"
	"ryoku/oni/wire"
)

// One engine per session keeps follow-up threads in memory.
type helperEngine interface {
	SetTarget(gate.Target)
	Call(context.Context, []byte, ...string) ([]byte, error)
	Stream(context.Context, []byte, func([]byte), ...string) error
}

const (
	oniHelperRunLongest   = 5 * time.Minute
	oniHelperSpeakLongest = 30 * time.Minute

	oniHelperMenuStale = time.Minute
)

// oniHelperRunEvent is one answer event (wire.HelperEvent).
type oniHelperRunEvent struct {
	Run          string `json:"run"`
	Thread       string `json:"thread"`
	Kind         string `json:"kind"`
	Text         string `json:"text"`
	Model        string `json:"model"`
	Provider     string `json:"provider"`
	ModelName    string `json:"modelName"`
	ProviderName string `json:"providerName"`
	// Asks is what is left of the free asks, in a "credits" event
	Asks   *wire.HelperAsks `json:"asks"`
	Tokens int              `json:"tokens"`
	Error  string           `json:"error"`
	Code   string           `json:"code"`

	Plan *wire.HelperPlan `json:"plan"`
	Show *wire.HelperShow `json:"show"`
}

// oniHelperSpeakEvent is one speech event (wire.HelperSpeakEvent).
type oniHelperSpeakEvent struct {
	Run     string `json:"run"`
	Kind    string `json:"kind"`
	Index   int    `json:"index"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
	Voice   string `json:"voice"`
	Stopped bool   `json:"stopped"`
	Error   string `json:"error"`
}

type oniHelperImage struct {
	Mime string `json:"mime"`
	Data string `json:"data"`
}

// oniHelperRunArgs is wire.HelperRunArgs.
type oniHelperRunArgs struct {
	Action     string             `json:"action"`
	Prompt     string             `json:"prompt"`
	Text       string             `json:"text"`
	Context    wire.HelperContext `json:"context"`
	Language   string             `json:"language"`
	Tone       string             `json:"tone"`
	Model      string             `json:"model"`
	Thread     string             `json:"thread"`
	Regenerate bool               `json:"regenerate"`
	Edit       bool               `json:"edit,omitempty"`
	Images     []oniHelperImage   `json:"images,omitempty"`
	App        *wire.HelperApp    `json:"app,omitempty"`
}

// oniHelperRunRequest is what QML sends to oni.helper.run.
type oniHelperRunRequest struct {
	Action   string   `json:"action"`
	Title    string   `json:"title"`
	Prompt   string   `json:"prompt"`
	Language string   `json:"language"`
	Tone     string   `json:"tone"`
	Model    string   `json:"model"`
	Text     string   `json:"text"`
	Copied   bool     `json:"copied"`
	Context  []string `json:"context"`
	Image    string   `json:"image"`
	ImageSeq uint64   `json:"imageSeq"`
	PageSeq  uint64   `json:"pageSeq"`
	Shown    string   `json:"shown"`
}

func (h *oniHelper) query(ctx context.Context, stdin []byte, failure string, args ...string) ([]byte, error) {
	out, err := h.d.engine.Call(ctx, stdin, args...)
	if err != nil {
		return nil, oniHelperSentence(err.Error(), failure)
	}
	return out, nil
}

// oniHelperSentence takes the first line the engine returned as the reason, when it
// reads as a sentence for the person.
func oniHelperSentence(stderr, failure string) error {
	line, _, _ := strings.Cut(strings.TrimSpace(stderr), "\n")
	line = strings.TrimSpace(strings.TrimPrefix(line, "ryoni:"))
	if line == "" || len(line) > 300 || !utf8.ValidString(line) || strings.ContainsAny(line, "\x00\x1b") {
		return errors.New(failure)
	}
	return errors.New(line)
}

// startRun opens a new thread on the selection.
func (h *oniHelper) startRun(req oniHelperRunRequest) (int, error) {
	epoch, err := h.access()
	if err != nil {
		return 0, err
	}
	req.Action = strings.TrimSpace(req.Action)
	req.Prompt = strings.TrimSpace(req.Prompt)
	if req.Action == "" && req.Prompt == "" {
		return 0, errors.New("Choose an action or type a question")
	}
	if req.Action == "" {
		req.Action = "ask"
	}
	if len(req.Prompt) > oniHelperTextMax || len(req.Text) > oniHelperTextMax || !utf8.ValidString(req.Prompt+req.Text+req.Title) {
		return 0, errors.New("Text is too large")
	}
	h.mu.Lock()
	ask := h.ask
	h.mu.Unlock()
	if ask != nil {
		return h.startJob(epoch, req)
	}
	images, err := h.runImages(req)
	if err != nil {
		return 0, err
	}
	h.mu.Lock()
	if !h.current(epoch) {
		h.mu.Unlock()
		return 0, errOniHelperOff
	}
	if err := h.namedLocked(req.Shown, req.Model, req.Prompt); err != nil {
		h.mu.Unlock()
		return 0, err
	}
	// A delayed Send must never pick up a newer image.
	if req.ImageSeq != 0 {
		if h.frame.Seq != req.ImageSeq || h.selection.image == "" || len(images) > 0 {
			h.mu.Unlock()
			return 0, errors.New("Choose the image again")
		}
		images = []oniHelperImage{{Mime: "image/png", Data: h.selection.image}}
	}
	text := h.selection.Text
	if req.Text != "" {
		text = req.Text
	} else if req.Copied {
		text = h.copied
	}
	if strings.TrimSpace(text) == "" && req.Prompt == "" && len(images) == 0 {
		h.mu.Unlock()
		return 0, errOniHelperNoText
	}
	sel := h.selection
	ctx := wire.HelperContext{Mode: oniHelperMode(sel.Mode), Source: sel.Source}
	if sel.Source == "browser" {
		ctx.Host = sel.Host
	}
	if req.PageSeq != 0 {
		if h.frame.Seq != req.PageSeq || sel.Source != "browser" || sel.URL == "" {
			h.mu.Unlock()
			return 0, errors.New("Choose the page again")
		}
		ctx.Page, ctx.URL, ctx.Title = true, sel.URL, sel.Title
	}
	args := oniHelperRunArgs{
		Action: req.Action, Prompt: req.Prompt, Text: text, Language: req.Language, Tone: req.Tone, Model: req.Model,
		Context: ctx, Images: images,
	}
	stop := h.runStop
	h.dropWaitingLocked()
	h.frame.Thread = ""
	h.frame.Pages = nil
	h.frame.Undo = false
	h.undo = nil
	h.first = args
	index := h.beginPageLocked(args, req.Title, 0)
	h.mu.Unlock()
	if stop != nil {
		stop()
	}
	return index, nil
}

func oniHelperMode(mode string) string {
	if mode == "write" {
		return "write"
	}
	return "read"
}

// runImages captures the screen or reads ryoshot's region for the
// composer's chips.
func (h *oniHelper) runImages(req oniHelperRunRequest) ([]oniHelperImage, error) {
	screen := false
	for _, item := range req.Context {
		switch item {
		case "screen":
			screen = true
		case "region", "copied":
		default:
			return nil, errors.New("Choose what to add to the question")
		}
	}
	switch {
	case req.Image != "":
		data, err := oniReadImage(req.Image)
		if err != nil {
			return nil, err
		}
		return []oniHelperImage{{Mime: "image/png", Data: data}}, nil
	case screen:
		h.mu.Lock()
		output := h.frame.Anchor.Output
		capture := h.captureScreen
		h.mu.Unlock()
		if output == "" {
			output = h.focused().Output
		}
		data, err := capture(output)
		if err != nil {
			return nil, err
		}
		return []oniHelperImage{{Mime: "image/png", Data: data}}, nil
	}
	return nil, nil
}

// followup asks about the shown answer in the same thread. With edit it is
// the last question asked again in other words: another answer to the same
// turn. The thread's first question has no earlier turn to keep, so its edit
// starts the thread again on the same selection.
func (h *oniHelper) followup(prompt, model, shown string, edit bool) (int, error) {
	epoch, err := h.access()
	if err != nil {
		return 0, err
	}
	prompt = strings.TrimSpace(prompt)
	if prompt == "" || len(prompt) > oniHelperTextMax || !utf8.ValidString(prompt) {
		return 0, errors.New("Type a follow-up question")
	}
	h.mu.Lock()
	if !h.current(epoch) {
		h.mu.Unlock()
		return 0, errOniHelperOff
	}
	if h.frame.Thread == "" || len(h.frame.Pages) == 0 {
		h.mu.Unlock()
		return 0, errOniHelperNoAnswer
	}
	last := h.frame.Pages[len(h.frame.Pages)-1]
	if err := h.namedLocked(shown, model, prompt); err != nil {
		h.mu.Unlock()
		return 0, err
	}
	args := oniHelperRunArgs{Action: "ask", Prompt: prompt, Thread: h.frame.Thread, Model: model}
	turn := last.Turn + 1
	if edit {
		turn = last.Turn
		switch {
		case last.Prompt == "":
			h.mu.Unlock()
			return 0, errors.New("There is no question to edit")
		case turn == 0:
			if h.first.Prompt == "" {
				h.mu.Unlock()
				return 0, errors.New("There is no question to edit")
			}
			args = h.first
			args.Prompt, args.Model, args.Thread = prompt, model, ""
			h.first.Prompt = prompt
			h.frame.Thread = ""
		default:
			args.Edit = true
		}
	}
	stop := h.runStop
	index := h.beginPageLocked(args, prompt, turn)
	h.mu.Unlock()
	if stop != nil {
		stop()
	}
	return index, nil
}

// regenerate runs the thread's last question again, on another model when
// one is named. Only the last turn can be answered again: the thread holds
// the later turns on its answer. A language asks a translation's first
// answer again in that language: the selection in a new thread, as an
// edited first question is.
func (h *oniHelper) regenerate(model, shown, language, title string) (int, error) {
	epoch, err := h.access()
	if err != nil {
		return 0, err
	}
	h.mu.Lock()
	if !h.current(epoch) {
		h.mu.Unlock()
		return 0, errOniHelperOff
	}
	if len(h.frame.Pages) == 0 {
		h.mu.Unlock()
		return 0, errOniHelperNoAnswer
	}
	last := h.frame.Pages[len(h.frame.Pages)-1]
	// the open answer names a model, so a one-press action asked again goes there too
	asked := last.Prompt
	if asked == "" {
		asked = shown
	}
	if err := h.namedLocked(shown, model, asked); err != nil {
		h.mu.Unlock()
		return 0, err
	}
	// A first answer refused before Ryoni kept a thread (a model that cannot
	// answer) is asked again from the selection, so Retry and another model work.
	fresh := h.frame.Thread == ""
	if fresh && (last.Turn != 0 || h.first.Action == "") {
		h.mu.Unlock()
		return 0, errOniHelperNoAnswer
	}
	args := oniHelperRunArgs{Action: last.Action, Prompt: last.Prompt, Language: last.Language, Thread: h.frame.Thread, Model: model, Regenerate: true}
	if fresh {
		args = h.first
		args.Model = model
	}
	if title == "" || language == "" {
		title = last.Title
	}
	if language = strings.TrimSpace(language); language != "" {
		if last.Action != "translate" || last.Turn != 0 || h.first.Action != "translate" || len(language) > 64 || !utf8.ValidString(language+title) {
			h.mu.Unlock()
			return 0, errors.New("Only a translation can change its language")
		}
		args = h.first
		args.Language, args.Model = language, model
		h.first.Language = language
		h.frame.Thread = ""
	}
	if model != "" {
		h.frame.Pick = model
	}
	args.Model = h.modelLocked(asked)
	stop := h.runStop
	index := h.beginPageLocked(args, title, last.Turn)
	h.mu.Unlock()
	if stop != nil {
		stop()
	}
	return index, nil
}

// modelLocked is the model that takes a question nobody named one for: the
// one the open answer was asked again on, else the chosen one. Only
// words the person typed below the ready model's name go there; a one-press
// action stays with Ember and its reason.
func (h *oniHelper) modelLocked(prompt string) string {
	if h.frame.Pick != "" {
		return h.frame.Pick
	}
	if m := h.frame.Status.Instead; m != nil && prompt != "" {
		return m.ID
	}
	return h.frame.Model
}

// namedLocked refuses a question that would go to another model than the one
// the person saw named, and says which one it would be: asked again, it goes.
func (h *oniHelper) namedLocked(shown, model, prompt string) error {
	if h.ask != nil && h.ask.named != "" {
		shown = h.ask.named
	}
	now := h.modelLocked(prompt)
	if shown == "" || model != "" || shown == now || prompt == "" && h.frame.Pick == "" && h.frame.Status.Instead != nil {
		return nil
	}
	if h.ask != nil {
		h.ask.named = now
	}
	var rows []oniHelperModel
	_ = json.Unmarshal(h.frame.Models, &rows)
	rows = append(rows, oniHelperModel{ID: now, Name: "another one"})
	i := slices.IndexFunc(rows, func(m oniHelperModel) bool { return m.ID == now })
	return fmt.Errorf("The model is now %s. Ask again to use it.", rows[i].Name)
}

// beginPageLocked adds a writing page and starts its run. The caller stops
// the run that was writing before, after unlocking.
func (h *oniHelper) beginPageLocked(args oniHelperRunArgs, title string, turn int) int {
	h.dropWaitingLocked()
	offer := h.leaveJobsLocked()
	if title == "" {
		title = args.Prompt
		if title == "" {
			title = args.Action
		}
	}
	if len(h.frame.Pages) >= oniHelperPagesMax {
		h.frame.Pages = h.frame.Pages[1:]
	}
	if n := len(h.frame.Pages); n > 0 && h.frame.Pages[n-1].State == "writing" {
		h.frame.Pages[n-1].State = "cancelled"
	}
	page := oniHelperPage{Turn: turn, Action: args.Action, Prompt: args.Prompt, Title: oniHelperPreview(title, 200), State: "writing", app: h.ask}
	if args.Action == "translate" {
		page.Language = args.Language
	}
	// named here, so a choice changed while this starts cannot take it
	if args.Model == "" {
		args.Model = h.modelLocked(args.Prompt)
	}
	h.frame.Pages = append(h.frame.Pages, page)
	index := len(h.frame.Pages) - 1
	h.frame.Page = index
	h.frame.Surface = "window"
	h.frame.Notice = ""
	offer()
	h.runGen++
	gen := h.runGen
	ctx, stop := context.WithTimeout(context.Background(), oniHelperRunLongest)
	h.runStop = stop

	h.runPage = index

	input, _ := json.Marshal(args)
	h.publishLocked()
	app := h.ask
	h.background(func() { h.stream(ctx, stop, gen, app, input) })
	return index
}

func (h *oniHelper) stream(ctx context.Context, stop context.CancelFunc, gen uint64, app *oniAskState, input []byte) {
	defer stop()
	ended := false
	err := h.d.engine.Stream(ctx, input, func(line []byte) {
		var event oniHelperRunEvent
		if !ended && json.Unmarshal(line, &event) == nil {
			// a plan nobody will see must not leave its preview behind
			if event.Kind == "plan" && event.Plan != nil && app != nil && (ctx.Err() != nil || !h.writing(gen)) {
				h.drop(app.app, event.Plan.ID)
				return
			}
			ended = h.applyEvent(gen, event)
		}
	}, "helper", "run")
	if ended {
		return
	}
	switch {
	case ctx.Err() != nil || errors.Is(err, context.Canceled):
		h.endPage(gen, "cancelled", "", "cancelled")
	case err != nil:
		h.endPage(gen, "error", oniHelperSentence(err.Error(), "Oni could not answer").Error(), "")
	default:
		h.endPage(gen, "error", "Oni could not answer", "")
	}
}

// applyEvent folds one event into the writing page; it reports whether the
// run has ended.
func (h *oniHelper) applyEvent(gen uint64, event oniHelperRunEvent) bool {
	h.mu.Lock()
	if gen != h.runGen || !h.on || h.runPage >= len(h.frame.Pages) {
		h.mu.Unlock()
		return false
	}
	page := &h.frame.Pages[h.runPage]
	if event.Run != "" {
		page.Run = event.Run
	}
	if event.Thread != "" && (h.frame.Thread == "" || h.frame.Thread == event.Thread) {
		h.frame.Thread = event.Thread
	}
	if event.Model != "" {
		page.Model = event.Model
	}
	if event.Provider != "" {
		page.Provider = event.Provider
	}
	if event.ModelName != "" {
		page.ModelName = oniHelperPreview(event.ModelName, 120)
	}
	if event.ProviderName != "" {
		page.ProviderName = oniHelperPreview(event.ProviderName, 80)
	}
	ended, errored := false, false
	switch event.Kind {
	case "start":
	case "delta":
		if len(page.Text)+len(event.Text) <= oniHelperAnswerMax && utf8.ValidString(event.Text) {
			page.Text += event.Text
		}
	case "tool":
		page.Steps++
	case "credits":
		if event.Asks != nil {
			h.frame.Status.Asks, h.frame.Status.UsedPercent = event.Asks, nil
		}
	case "plan":
		if event.Plan != nil && page.app != nil {
			page.Plan = &oniPagePlan{HelperPlan: *event.Plan, State: "waiting"}
			// what it found on the way is not the answer any more
			page.Show = nil
		}
	case "show":
		page.Show = event.Show
	case "done":
		if event.Text != "" && len(event.Text) <= oniHelperAnswerMax && utf8.ValidString(event.Text) {
			page.Text = event.Text
		}
		page.Tokens = event.Tokens
		page.State = "done"
		ended = true
	case "error":
		page.Error = oniHelperPreview(event.Error, 300)
		page.Code = event.Code
		if event.Code == "cancelled" {
			page.State = "cancelled"
			h.dropPageLocked(page)
		} else {
			page.State = "error"
			errored = true
			h.dropPageLocked(page)
			if !h.frame.Status.Ready && h.frame.Status.FixAction != "" {
				page.Fix, page.FixAction = h.frame.Status.Fix, h.frame.Status.FixAction
			}
		}
		ended = true
	default:
		h.mu.Unlock()
		return false
	}
	if ended {
		h.runStop = nil

	}
	epoch := h.epoch
	// the answer took one of the free asks the window counts
	counted := ended && h.frame.Status.Asks != nil
	h.publishLocked()
	h.mu.Unlock()
	if errored || counted {
		h.background(func() { h.refreshStatus(epoch, gen) })
	}
	return ended
}

// endPage closes a run that ended without an event saying how.
func (h *oniHelper) endPage(gen uint64, state, message, code string) {
	h.mu.Lock()
	if gen != h.runGen || !h.on || h.runPage >= len(h.frame.Pages) {
		h.mu.Unlock()
		return
	}
	page := &h.frame.Pages[h.runPage]
	if page.State != "writing" {
		h.mu.Unlock()
		return
	}
	page.State, page.Error, page.Code = state, message, code
	h.dropPageLocked(page)
	h.runStop = nil
	epoch := h.epoch
	h.publishLocked()
	h.mu.Unlock()
	if state == "error" {
		h.background(func() { h.refreshStatus(epoch, gen) })
	}
}

func (h *oniHelper) cancel() {
	h.mu.Lock()
	// a job under way in this window is told to finish or roll back what it holds
	for _, page := range h.frame.Pages {
		if page.Plan != nil && h.jobs[page.Plan.ID] != nil {
			h.jobs[page.Plan.ID]()
		}
	}
	stop := h.runStop
	h.runStop = nil
	gen := h.runGen
	h.mu.Unlock()
	if stop != nil {
		stop()
		h.endPage(gen, "cancelled", "", "cancelled")
	}
}

// refreshStatus reads helper.status, and gives a failed page the fix.
func (h *oniHelper) refreshStatus(epoch, gen uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	asked := h.asked.Add(1)
	out, err := h.query(ctx, nil, "", "helper", "status")
	var status oniHelperStatus
	if err != nil || json.Unmarshal(out, &status) != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.current(epoch) {
		return
	}
	h.setStatusLocked(status, asked)
	status = h.frame.Status
	if gen == h.runGen && h.runPage < len(h.frame.Pages) {
		page := &h.frame.Pages[h.runPage]
		if page.State == "error" && !status.Ready && status.FixAction != "" {
			page.Fix, page.FixAction = status.Fix, status.FixAction
		}
	}
	h.publishLocked()
}

// refreshMenu reads the actions, the models and the status when a surface
// opens and what it holds is older than a minute.
func (h *oniHelper) refreshMenu(epoch uint64) {
	h.mu.Lock()
	if !h.current(epoch) || (!h.refresh.IsZero() && h.now().Sub(h.refresh) < oniHelperMenuStale) {
		h.mu.Unlock()
		return
	}
	h.refresh = h.now()
	h.mu.Unlock()
	h.reloadMenu(epoch)
}

func (h *oniHelper) reloadMenu(epoch uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var actions struct {
		Actions json.RawMessage `json:"actions"`
	}
	var status oniHelperStatus
	actionsOut, actionsErr := h.query(ctx, nil, "", "helper", "actions")
	modelsOut, modelsErr := h.query(ctx, nil, "", "helper", "models")
	asked := h.asked.Add(1)
	statusOut, statusErr := h.query(ctx, nil, "", "helper", "status")
	appsOut, appsErr := h.query(ctx, nil, "", "helper", "apps")
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.current(epoch) {
		return
	}
	if actionsErr == nil && json.Unmarshal(actionsOut, &actions) == nil && bytes.HasPrefix(bytes.TrimSpace(actions.Actions), []byte("[")) {
		h.frame.Actions = actions.Actions
	}
	if trimmed := bytes.TrimSpace(modelsOut); modelsErr == nil && json.Valid(trimmed) && bytes.HasPrefix(trimmed, []byte("[")) {
		h.frame.Models = append(json.RawMessage(nil), trimmed...)
	}
	if statusErr == nil && json.Unmarshal(statusOut, &status) == nil {
		h.setStatusLocked(status, asked)
	}
	var apps []gate.App
	if appsErr == nil && json.Unmarshal(appsOut, &apps) == nil {
		h.apps = apps
	}
	h.publishLocked()
}

// setStatusLocked names the ready model beside every state without Ember. Once
// named it stays while the account cannot be read: with the network gone the
// next words would otherwise go to Ember. Of two readings under way at once the
// one asked for last holds, whichever ends last.
func (h *oniHelper) setStatusLocked(status oniHelperStatus, asked uint64) {
	if asked < h.answered {
		return
	}
	h.answered = asked
	named := h.frame.Status.Instead != nil && gate.Unread(status.Why)
	if h.settings.Target == (gate.Target{}) && (named || gate.NoEmber(status.Why)) {
		status.Instead = oniReadyModel(h.frame.Models)
	}
	h.frame.Status = status
}

// oniReadyModel is the first default nothing speaks against: Ryoni Auto, then
// the one Pi or OMP uses itself. One on this computer comes last, as it can
// only show settings.
func oniReadyModel(raw json.RawMessage) *oniHelperModel {
	var rows []struct {
		oniHelperModel
		Default bool   `json:"default"`
		Local   bool   `json:"local"`
		Why     string `json:"why"`
	}
	if json.Unmarshal(raw, &rows) != nil {
		return nil
	}
	var here *oniHelperModel
	for i := range rows {
		if row := &rows[i]; !row.Default || row.Why != "" || row.ID == "" {
			continue
		} else if !row.Local {
			return &row.oniHelperModel
		} else if here == nil {
			here = &row.oniHelperModel
		}
	}
	return here
}

// keep keeps the selection (or text) as a local excerpt.
func (h *oniHelper) keep(text string) error {
	epoch, err := h.access()
	if err != nil {
		return err
	}
	h.mu.Lock()
	sel := h.selection
	h.mu.Unlock()
	if text == "" {
		text = sel.Text
	}
	if strings.TrimSpace(text) == "" || len(text) > oniHelperTextMax || !utf8.ValidString(text) {
		return errors.New("Select some text to keep")
	}
	input, _ := json.Marshal(map[string]any{"text": text, "source": map[string]string{"app": sel.App, "url": sel.URL, "title": sel.Title}})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := h.query(ctx, input, "Oni could not keep this excerpt", "helper", "keep"); err != nil {
		return err
	}
	h.notice(epoch, "Excerpt saved")
	return nil
}

// saveAction keeps a typed question as a menu row.
func (h *oniHelper) saveAction(title, prompt, mode string) (any, error) {
	epoch, err := h.access()
	if err != nil {
		return nil, err
	}
	title, prompt = strings.TrimSpace(title), strings.TrimSpace(prompt)
	if title == "" || prompt == "" || len(title) > 200 || len(prompt) > 4000 || !utf8.ValidString(title+prompt) {
		return nil, errors.New("Name the action and type its question")
	}
	if mode != "read" && mode != "write" && mode != "both" {
		mode = "both"
	}
	input, _ := json.Marshal(map[string]string{"title": title, "prompt": prompt, "mode": mode})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := h.query(ctx, input, "Oni could not save this action", "helper", "action", "save")
	if err != nil {
		return nil, err
	}
	if !json.Valid(out) {
		return nil, errors.New("Oni could not save this action")
	}
	h.reloadMenu(epoch)
	return json.RawMessage(bytes.TrimSpace(out)), nil
}

func (h *oniHelper) removeAction(id string) error {
	epoch, err := h.access()
	if err != nil {
		return err
	}
	if id == "" || len(id) > 128 || strings.ContainsAny(id, " \t\n") {
		return errors.New("Choose a saved action")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := h.query(ctx, nil, "Oni could not remove this action", "helper", "action", "remove", id); err != nil {
		return err
	}
	h.reloadMenu(epoch)
	return nil
}

// voices lists the read-aloud voices.
func (h *oniHelper) voices() (any, error) {
	if _, err := h.access(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := h.query(ctx, nil, "Oni could not list the voices", "helper", "voices")
	if err != nil {
		return nil, err
	}
	if !json.Valid(out) {
		return nil, errors.New("Oni could not list the voices")
	}
	return json.RawMessage(bytes.TrimSpace(out)), nil
}

// speak reads text (or the shown answer) aloud. A new reading replaces the
// one before; the process runs only while it reads.
func (h *oniHelper) speak(text, voice string, speed float64) error {
	epoch, err := h.access()
	if err != nil {
		return err
	}
	text, err = h.shownAnswer(text)
	if err != nil {
		return err
	}
	if speed < 0 || speed > 4 || len(voice) > 512 {
		return errors.New("Choose a voice and speed")
	}
	input, _ := json.Marshal(map[string]any{"text": text, "voice": voice, "speed": speed})
	h.mu.Lock()
	if !h.current(epoch) {
		h.mu.Unlock()
		return errOniHelperOff
	}
	old := h.speakStop
	h.speakGen++
	gen := h.speakGen
	ctx, stop := context.WithTimeout(context.Background(), oniHelperSpeakLongest)
	h.speakStop = stop
	h.frame.Speak = oniHelperSpeak{State: "starting", Voice: voice, Speed: h.frame.Speak.Speed}
	if speed > 0 {
		h.frame.Speak.Speed = speed
	}
	h.publishLocked()
	h.mu.Unlock()
	if old != nil {
		old()
	}
	h.background(func() { h.readAloud(ctx, stop, gen, input) })
	return nil
}

func (h *oniHelper) readAloud(ctx context.Context, stop context.CancelFunc, gen uint64, input []byte) {
	defer stop()
	ended := false
	err := h.d.engine.Stream(ctx, input, func(line []byte) {
		var event oniHelperSpeakEvent
		if !ended && json.Unmarshal(line, &event) == nil {
			ended = h.applySpeak(gen, event)
		}
	}, "helper", "speak", "--json")
	if ended {
		return
	}
	switch {
	case ctx.Err() != nil || errors.Is(err, context.Canceled):
		h.applySpeak(gen, oniHelperSpeakEvent{Kind: "done", Stopped: true})
	case err != nil:
		h.applySpeak(gen, oniHelperSpeakEvent{Kind: "error", Error: oniHelperSentence(err.Error(), "Oni could not read this aloud").Error()})
	default:
		h.applySpeak(gen, oniHelperSpeakEvent{Kind: "done"})
	}
}

func (h *oniHelper) applySpeak(gen uint64, event oniHelperSpeakEvent) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if gen != h.speakGen || !h.on {
		return false
	}
	s := &h.frame.Speak
	if event.Run != "" {
		s.Run = event.Run
	}
	if event.Voice != "" {
		s.Voice = event.Voice
	}
	ended := false
	switch event.Kind {
	case "start":
		s.State = "reading"
	case "sentence":
		s.State = "reading"
		s.Index, s.Start, s.End = event.Index, event.Start, event.End
	case "done":
		s.State = "done"
		ended = true
	case "error":
		s.State = "error"
		s.Error = oniHelperPreview(event.Error, 300)
		ended = true
	default:
		return false
	}
	if ended {
		h.speakStop = nil
	}
	h.publishLocked()
	return ended
}

func (h *oniHelper) speakStopNow() {
	h.mu.Lock()
	stop := h.speakStop
	h.speakStop = nil
	gen := h.speakGen
	h.mu.Unlock()
	if stop != nil {
		stop()
		h.applySpeak(gen, oniHelperSpeakEvent{Kind: "done", Stopped: true})
	}
}
