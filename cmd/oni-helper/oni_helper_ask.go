package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"ryoku/oni/internal/gate"
	"ryoku/oni/wire"
)

// Asking an app: the app's button, or the key in its window, opens the question
// box for it. The model plans; the app's own command does the plan once the
// person says yes.

const (
	oniAskContextMax = 64 << 10
	oniAskJobLongest = 10 * time.Minute
	oniAskStopWait   = 10 * time.Second
)

var errOniPlanGone = errors.New("This plan is too old. Ask again.")

// oniAsk is what the window shows of the app being asked. Code and Why are set
// when it cannot be asked at all.
type oniAsk struct {
	App      string `json:"app"`
	Name     string `json:"name"`
	Oni      string `json:"oni"`
	Where    string `json:"where"`
	About    string `json:"about"`
	Question string `json:"question"`
	Why      string `json:"why,omitempty"`
	Code     string `json:"code,omitempty"`
}

// oniAskState is the daemon's own side of it: the command to run and the
// context to hand on unchanged.
type oniAskState struct {
	app     gate.App
	context json.RawMessage
	// named is the model its question was sent under: the answer shows no name
	named string
}

// oniPagePlan is a plan and where it stands: waiting, working, done, failed,
// undoing or undone.
type oniPagePlan struct {
	wire.HelperPlan
	State   string `json:"state"`
	receipt string
}

type oniProgress struct {
	Done  int    `json:"done"`
	Total int    `json:"total"`
	Text  string `json:"text"`
}

type oniAppResult struct {
	OK   bool   `json:"ok"`
	Code string `json:"code"`
	Said string `json:"said"`
	Undo string `json:"undo"`
	// Again asks for the person's question once more, now that the yes allows an answer.
	Again bool `json:"again"`
}

// oniJobUndo is put back for a job whose window is gone.
type oniJobUndo struct {
	app     gate.App
	receipt string
	thread  string
}

// lookupApp is Ryoni's row for an app, by its id or the window's app id. A
// miss reads the table again only with fresh set: the key is pressed in every
// window, and must not start Ryoni each time.
func (h *oniHelper) lookupApp(match func(gate.App) bool, fresh bool) (gate.App, error) {
	h.mu.Lock()
	apps := h.apps
	h.mu.Unlock()
	if i := slices.IndexFunc(apps, match); i >= 0 {
		return apps[i], nil
	}
	if apps != nil && !fresh {
		return gate.App{}, errOniHelperNoAnswer
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := h.d.engine.Call(ctx, nil, "helper", "apps")
	if err != nil {
		if !fresh {
			// a Ryoni that cannot say is asked again at the next menu refresh
			h.mu.Lock()
			h.apps = []gate.App{}
			h.mu.Unlock()
		}
		return gate.App{}, err
	}
	var read []gate.App
	if json.Unmarshal(out, &read) != nil {
		return gate.App{}, wire.NewError(wire.CodeUnavailable, "Update Ryoni to ask apps for things.")
	}
	h.mu.Lock()
	h.apps = read
	h.mu.Unlock()
	if i := slices.IndexFunc(read, match); i >= 0 {
		return read[i], nil
	}
	return gate.App{}, wire.NewError(wire.CodeNotFound, "Oni Helper cannot ask this app yet. Update Ryoni.")
}

// askApp opens the question box for an app, with the context its button sent.
func (h *oniHelper) askApp(id string, raw json.RawMessage) error {
	epoch, err := h.access()
	if err != nil {
		return err
	}
	var given struct {
		Where    string         `json:"where"`
		About    string         `json:"about"`
		Question string         `json:"question"`
		Button   *oniHelperRect `json:"button"`
	}
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	if len(raw) > oniAskContextMax || !utf8.Valid(raw) || !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") || json.Unmarshal(raw, &given) != nil {
		return errors.New("Oni Helper could not read what the app sent.")
	}
	if len(id) > 32 {
		return errors.New("Oni Helper cannot ask this app yet.")
	}
	ask := oniAsk{App: id, Where: oniAskLine(given.Where, 80), About: oniAskLine(given.About, 80)}
	if len(given.Question) <= oniHelperTextMax {
		ask.Question = given.Question
	}
	app, err := h.lookupApp(func(a gate.App) bool { return a.ID == id }, true)
	switch {
	case wire.CodeOf(err) == "no-ryoni":
		ask.Name, ask.Why, ask.Code = id, "Install Ryoni to use this.", "no-ryoni"
	case err != nil:
		return errors.New(oniSentence(err))
	default:
		ask.Name, ask.Oni = app.Name, app.Oni
	}
	win := h.focused()
	// a bubble that just closed can still hold the focus when the button is pressed
	for i := 0; i < 6 && given.Button != nil && app.Window != "" && win.App != app.Window; i++ {
		time.Sleep(50 * time.Millisecond)
		win = h.focused()
	}
	// the button's box is only worth something in the app's own window
	var ext *oniTextExtents
	if b := given.Button; b != nil && win.App == app.Window && b.X >= 0 && b.Y >= 0 && b.W > 0 && b.H > 0 && b.X < 1<<15 && b.Y < 1<<15 && b.W < 1<<12 && b.H < 1<<12 {
		ext = &oniTextExtents{screen: *b, window: *b}
	}
	anchor := h.extentsAnchor(win, ext)
	if r := anchor.Rect; r != nil && ext != nil && win.Placed && win.Width > 0 {
		anchor.Within = &oniHelperRect{X: r.X - ext.window.X, Y: r.Y - ext.window.Y, W: win.Width, H: win.Height}
	}
	return h.presentAsk(epoch, ask, &oniAskState{app: app, context: raw}, anchor)
}

// askFocused is the key pressed with nothing selected: it reports whether the
// focused window's app opened its own question box.
func (h *oniHelper) askFocused(epoch uint64, win oniHelperWindow) bool {
	if win.App == "" {
		return false
	}
	app, err := h.lookupApp(func(a gate.App) bool { return a.Window == win.App }, false)
	if err != nil || app.NoContext {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, app.Command[0], append(slices.Clone(app.Command[1:]), "context")...)
	cmd.WaitDelay = 100 * time.Millisecond
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return false
	}
	out, readErr := io.ReadAll(io.LimitReader(pipe, oniAskContextMax+1))
	if len(out) > oniAskContextMax {
		cancel()
	}
	// a command that answers nothing has no context to give
	if cmd.Wait() != nil || readErr != nil || !bytes.HasPrefix(bytes.TrimSpace(out), []byte("{")) {
		return false
	}
	return h.askApp(app.ID, out) == nil
}

func (h *oniHelper) presentAsk(epoch uint64, ask oniAsk, state *oniAskState, anchor oniHelperAnchor) error {
	h.mu.Lock()
	if !h.current(epoch) {
		h.mu.Unlock()
		return errOniHelperOff
	}
	stopRun, stopSpeak := h.runStop, h.speakStop
	offer := h.leaveJobsLocked()
	h.clearLocked()
	h.undo = nil
	offer()
	h.browser = nil
	if ask.Code == "" {
		h.ask = state
	}
	h.selection = oniHelperSelection{Mode: "read", App: state.app.Window}
	h.frame.Selection = h.selection
	h.frame.Ask = &ask
	h.frame.Seq++
	h.frame.Keyboard = true
	h.frame.Anchor = anchor
	h.frame.Surface = "composer"
	h.publishLocked()
	h.mu.Unlock()
	if stopRun != nil {
		stopRun()
	}
	if stopSpeak != nil {
		stopSpeak()
	}
	h.background(func() { h.refreshMenu(epoch) })
	return nil
}

// startJob is a first question to the app. Nothing of the screen, the
// clipboard or a page goes with it.
func (h *oniHelper) startJob(epoch uint64, req oniHelperRunRequest) (int, error) {
	if req.Prompt == "" {
		return 0, errors.New("Type what you want first")
	}
	h.mu.Lock()
	if !h.current(epoch) || h.ask == nil {
		h.mu.Unlock()
		return 0, errOniHelperOff
	}
	h.ask.named = ""
	if err := h.namedLocked(req.Shown, req.Model, req.Prompt); err != nil {
		h.mu.Unlock()
		return 0, err
	}
	h.ask.named = h.modelLocked(req.Prompt)
	args := oniHelperRunArgs{Action: "ask", Prompt: req.Prompt, Model: req.Model, App: &wire.HelperApp{ID: h.ask.app.ID, Context: h.ask.context}}
	stop := h.runStop
	h.dropWaitingLocked()
	h.frame.Thread = ""
	h.frame.Pages = nil
	h.first = args
	index := h.beginPageLocked(args, req.Title, 0)
	h.mu.Unlock()
	if stop != nil {
		stop()
	}
	return index, nil
}

func (h *oniHelper) writing(gen uint64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return gen == h.runGen && h.on
}

// noteLocked tells the thread what became of its plan. The engine only keeps
// a line in memory, and it has to be there before the next question.
func (h *oniHelper) noteLocked(thread, line string) {
	if thread == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, _ = h.d.engine.Call(ctx, []byte(line), "helper", "note", thread)
}

// drop makes the app forget a plan and clear its preview.
func (h *oniHelper) drop(app gate.App, plan string) {
	h.background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, app.Command[0], append(slices.Clone(app.Command[1:]), "drop", plan)...)
		cmd.WaitDelay = time.Second
		_ = cmd.Run()
	})
}

func (h *oniHelper) dropPageLocked(page *oniHelperPage) {
	if page.Plan == nil || page.Plan.State != "waiting" || page.app == nil {
		return
	}
	h.drop(page.app.app, page.Plan.ID)
	page.Plan = nil
}

func (h *oniHelper) dropWaitingLocked() {
	for i := range h.frame.Pages {
		if page := &h.frame.Pages[i]; page.Plan != nil && page.Plan.State == "waiting" {
			h.noteLocked(h.frame.Thread, "The person did not take that plan. Nothing was changed.")
			h.dropPageLocked(page)
		}
	}
}

func (h *oniHelper) planPageLocked(plan string) *oniHelperPage {
	for i := range h.frame.Pages {
		if page := &h.frame.Pages[i]; page.Plan != nil && page.Plan.ID == plan && page.app != nil {
			return page
		}
	}
	return nil
}

// decide is the person's yes or no. A yes runs the plan once however often it
// is pressed; a no closes the window.
func (h *oniHelper) decide(plan string, yes bool) error {
	h.mu.Lock()
	page := h.planPageLocked(plan)
	if page == nil || page.Plan.State != "waiting" {
		_, running := h.jobs[plan]
		h.mu.Unlock()
		if page != nil || yes && running {
			return nil
		}
		return errOniPlanGone
	}
	if !yes {
		h.noteLocked(h.frame.Thread, "The person said no to that plan. Nothing was changed.")
		h.dropPageLocked(page)
		h.mu.Unlock()
		h.dismiss()
		return nil
	}
	page.Plan.State = "working"
	h.runJobLocked(page.app.app, "apply", plan, plan, h.frame.Thread)
	h.publishLocked()
	h.mu.Unlock()
	return nil
}

// undoPlan puts back what a plan did, while its window is up.
func (h *oniHelper) undoPlan(plan string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	page := h.planPageLocked(plan)
	if page == nil || page.Plan.receipt == "" || page.Plan.State != "done" && page.Plan.State != "failed" {
		return errors.New("There is nothing to put back")
	}
	page.Plan.State, page.Undo = "undoing", false
	h.runJobLocked(page.app.app, "undo", page.Plan.receipt, plan, h.frame.Thread)
	h.publishLocked()
	return nil
}

// lookPlan takes Put back away when the person used the app's own. It is asked
// when the window gets the pointer or grows back; an app that cannot say keeps
// what is shown.
func (h *oniHelper) lookPlan(plan string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	page := h.planPageLocked(plan)
	if page == nil || page.Plan.receipt == "" || page.Plan.State != "done" && page.Plan.State != "failed" || h.looking {
		return nil
	}
	h.looking = true
	app, receipt, thread := page.app.app, page.Plan.receipt, h.frame.Thread
	h.background(func() {
		back := oniIsBack(app, receipt)
		h.mu.Lock()
		defer h.mu.Unlock()
		h.looking = false
		page := h.planPageLocked(plan)
		if back && page != nil && page.Plan.receipt == receipt && page.Undo {
			h.endJobLocked(app, "undo", plan, thread, oniWasBack(app))
		}
	})
	return nil
}

// oniIsBack asks the app whether a job was put back already.
func oniIsBack(app gate.App, receipt string) bool {
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, app.Command[0], append(slices.Clone(app.Command[1:]), "show", receipt)...)
	cmd.WaitDelay = oniAskStopWait
	out, err := cmd.Output()
	var job struct{ ID, State string }
	return err == nil && json.Unmarshal(out, &job) == nil && job.State == "back" && (job.ID == "" || job.ID == receipt)
}

func oniWasBack(app gate.App) oniAppResult {
	return oniAppResult{OK: true, Said: "Put back in " + app.Name + "."}
}

// leaveJobsLocked takes the way back out of a window that is closed or goes on
// to the next question. offer then puts it on a notice.
func (h *oniHelper) leaveJobsLocked() (offer func()) {
	offer, thread := func() {}, h.frame.Thread
	for i := range h.frame.Pages {
		page := &h.frame.Pages[i]
		if page.app == nil || page.Plan == nil || page.Plan.receipt == "" || page.Plan.State != "done" && page.Plan.State != "failed" {
			continue
		}
		app, receipt, said := page.app.app, page.Plan.receipt, page.Said
		page.Plan.receipt, page.Undo = "", false
		offer = func() { h.offerUndoLocked(app, receipt, thread, said) }
	}
	return offer
}

func (h *oniHelper) offerUndoLocked(app gate.App, receipt, thread, said string) {
	h.undo = &oniHelperUndo{job: &oniJobUndo{app: app, receipt: receipt, thread: thread}}
	h.frame.Undo = true
	h.setNoticeLocked(said)
}

// undoClosed is Undo on the notice of a job that ended after its window closed.
func (h *oniHelper) undoClosed(job *oniJobUndo) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.runJobLocked(job.app, "undo", job.receipt, "", job.thread)
}

// runJobLocked runs apply or undo on its own: closing the window does not stop
// it, turning the helper off or cancel does.
func (h *oniHelper) runJobLocked(app gate.App, verb, id, plan, thread string) {
	ctx, stop := context.WithTimeout(context.Background(), oniAskJobLongest)
	key := plan
	if key == "" {
		key = id
	}
	if h.jobs == nil {
		h.jobs = map[string]context.CancelFunc{}
	}
	h.jobs[key] = stop
	h.background(func() {
		defer stop()
		result := oniRunApp(ctx, app, verb, id, func(p oniProgress) {
			h.mu.Lock()
			defer h.mu.Unlock()
			if page := h.planPageLocked(plan); page != nil {
				page.Progress = &p
				h.publishLocked()
			}
		})
		// gone is also a receipt too old to use, and that did fail
		if verb == "undo" && result.Code == "gone" && oniIsBack(app, id) {
			result = oniWasBack(app)
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.jobs, key)
		h.endJobLocked(app, verb, plan, thread, result)
	})
}

func (h *oniHelper) endJobLocked(app gate.App, verb, plan, thread string, result oniAppResult) {
	// why something failed is for the person: such words can hold paths and names
	switch {
	case verb == "apply" && result.OK:
		h.noteLocked(thread, "The person said yes. "+oniNameless(result.Said))
	case verb == "apply":
		h.noteLocked(thread, "The person said yes, but it did not work, or only in part. The app told the person why. Look again before you say what is true now.")
	case result.OK:
		h.noteLocked(thread, "The person had it put back. "+oniNameless(result.Said))
	default:
		h.noteLocked(thread, "The person asked to have it put back, but that did not work, or only in part.")
	}
	if !h.on {
		return
	}
	page := h.planPageLocked(plan)
	if page == nil {
		// a put back that failed is offered again with the receipt the app still takes
		if result.Undo != "" {
			h.offerUndoLocked(app, result.Undo, thread, result.Said)
		} else {
			h.setNoticeLocked(result.Said)
		}
		h.publishLocked()
		return
	}
	page.Progress, page.Said, page.Code = nil, result.Said, result.Code
	page.Plan.receipt, page.Undo = result.Undo, result.Undo != ""
	switch {
	case !result.OK:
		page.Plan.State = "failed"
	case verb == "undo":
		page.Plan.State, page.Plan.receipt, page.Undo = "undone", "", false
	default:
		page.Plan.State = "done"
	}
	// the next question was already asked, so this page is not on screen
	if page != &h.frame.Pages[len(h.frame.Pages)-1] {
		h.leaveJobsLocked()()
	} else if verb == "apply" && result.Again {
		bubble := h.ask
		h.background(func() {
			_, err := h.regenerate("", "", "", "")
			h.mu.Lock()
			defer h.mu.Unlock()
			// nobody pressed this one, so nobody else says why it did not go
			if err != nil && bubble != nil && h.ask == bubble {
				h.setNoticeLocked(err.Error())
				h.publishLocked()
			}
		})
	}
	h.publishLocked()
}

// oniNameless takes the account's name out of a line the model will read: the home
// folder is "~", and a folder named after the account, as drives have, is "…".
func oniNameless(line string) string {
	home, err := os.UserHomeDir()
	if err != nil || len(home) < 2 {
		return line
	}
	line = strings.ReplaceAll(line, home, "~")
	name := regexp.QuoteMeta(filepath.Base(home))
	return regexp.MustCompile(`/`+name+`(/|\b)`).ReplaceAllString(line, "/…$1")
}

// oniRunApp runs one of the app's verbs, with the id as one argument, and reads
// its JSON lines. Everything it prints is checked before it is shown.
func oniRunApp(ctx context.Context, app gate.App, verb, id string, progress func(oniProgress)) oniAppResult {
	failed := func(said string) oniAppResult { return oniAppResult{Code: "failed", Said: said} }
	if !wire.HelperIDValid(id) {
		return failed(errOniPlanGone.Error())
	}
	cmd := exec.CommandContext(ctx, app.Command[0], append(slices.Clone(app.Command[1:]), verb, id)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = oniAskStopWait
	reader, writer := io.Pipe()
	cmd.Stdout = writer
	if cmd.Start() != nil {
		return failed("Update " + app.Name + " to ask it for things.")
	}
	finished := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		writer.Close()
		finished <- err
	}()
	var last []byte
	in := bufio.NewScanner(reader)
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		last = append(last[:0], in.Bytes()...)
		var line struct{ Progress *oniProgress }
		if utf8.Valid(last) && json.Unmarshal(last, &line) == nil && line.Progress != nil {
			p := *line.Progress
			if p.Done >= 0 && p.Total >= 0 && wire.HelperWords(p.Text, 0, 200) {
				progress(p)
			}
		}
	}
	if in.Err() != nil {
		// keep draining, so a command that says too much can still finish
		last = nil
		_, _ = io.Copy(io.Discard, reader)
	}
	exit := <-finished
	var result struct {
		OK    *bool
		Code  string
		Said  string
		Undo  string
		Again bool
	}
	parsed := json.Unmarshal(last, &result) == nil && result.OK != nil
	// whatever else is wrong with the answer, the way back is never lost
	var receipt string
	if parsed && wire.HelperIDValid(result.Undo) {
		receipt = result.Undo
	}
	said := ""
	if parsed && utf8.Valid(last) {
		// too long is cut, never refused
		if runes := []rune(result.Said); len(runes) > 300 {
			result.Said = string(runes[:300])
		}
		if wire.HelperWords(result.Said, 1, 300) {
			said = result.Said
		}
	}
	if said == "" || *result.OK && exit != nil {
		if ctx.Err() != nil {
			said = "Stopped. Check what changed in " + app.Name + "."
		} else {
			said = app.Name + " did not say what it did. Check it before you try again."
		}
		return oniAppResult{Code: "failed", Said: said, Undo: receipt}
	}
	out := oniAppResult{OK: *result.OK, Said: said, Undo: receipt, Again: *result.OK && result.Again}
	if !out.OK {
		out.Code = result.Code
		if !slices.Contains([]string{"stale", "gone", "denied", "failed"}, out.Code) {
			out.Code = "failed"
		}
		// only a plan grows old; a put back that fails says why itself
		if out.Code == "gone" && verb == "apply" {
			out.Said = errOniPlanGone.Error()
		}
	}
	return out
}

// openShown opens one of the things a tool found. Only a target on screen is
// taken.
func (h *oniHelper) openShown(target string) error {
	h.mu.Lock()
	var app gate.App
	for _, page := range h.frame.Pages {
		if page.app != nil && page.Show != nil && slices.ContainsFunc(page.Show.Items, func(i wire.HelperShowItem) bool { return i.Target == target }) {
			app = page.app.app
		}
	}
	h.mu.Unlock()
	if len(app.Command) == 0 {
		return errors.New("This is not on screen any more. Ask again.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, app.Command[0], append(slices.Clone(app.Command[1:]), "open", target)...)
	cmd.WaitDelay = time.Second
	if cmd.Run() != nil {
		return errors.New(app.Name + " could not open this.")
	}
	return nil
}

// oniAskLine is a line from the app as the window shows it: one line, bounded.
func oniAskLine(text string, most int) string {
	text = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, text))
	if runes := []rune(text); len(runes) > most {
		return string(runes[:most])
	}
	return text
}

func oniSentence(err error) string {
	var we *wire.Error
	if errors.As(err, &we) && we.Message != "" {
		return we.Message
	}
	return err.Error()
}
