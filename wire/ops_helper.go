package wire

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TopicHelper carries the events of one or more concurrent runs.
const TopicHelper = "helper"

const (
	HelperRulesMax  = 4 << 10
	HelperPromptMax = 4 << 10
)

// Default pins.
var (
	HelperDefaultPinsRead  = []string{HelperActionTranslate, HelperActionExplain, HelperActionSummarize}
	HelperDefaultPinsWrite = []string{HelperActionImprove, HelperActionGrammar, HelperActionTranslate}
)

// Fix actions: the one thing that makes the helper ready, for a button.
const (
	HelperFixOni        = "oni.on"
	HelperFixHelper     = "helper.on"
	HelperFixGate       = "gate.on"
	HelperFixProvider   = "gate.provider"
	HelperFixModel      = "helper.model"
	HelperFixKuraUnlock = "kura.unlock"
)

// HelperStatus is Oni Helper as the person sees it.
type HelperStatus struct {
	On bool `json:"on"`
	// Ready is true when a quick action can be answered now.
	Ready bool `json:"ready"`
	// Why says in one sentence why it is not ready; empty when it is.
	Why string `json:"why"`
	// Fix says what the person should do, FixAction names it for a button
	// (one of the HelperFix values); both empty when ready.
	Fix       string `json:"fix"`
	FixAction string `json:"fixAction"`
	// Model is what answers the quick actions: a Gate model id, or "Auto".
	Model    string          `json:"model"`
	Browsers []HelperBrowser `json:"browsers"`
	HelperLeft
}

// HelperLeft is what is left of this month's Ember; empty when another model
// answers or it is not known.
type HelperLeft struct {
	// UsedPercent is how much of the plan's allowance is used.
	UsedPercent *float64 `json:"usedPercent,omitempty"`
	// Asks is there instead for someone without the plan, who has a number of free asks.
	Asks *HelperAsks `json:"asks,omitempty"`
}

type HelperAsks struct {
	Limit int `json:"limit"`
	Left  int `json:"left"`
	// NextAt is when one comes back, in milliseconds; 0 when none is missing or no one said.
	NextAt int64 `json:"nextAt,omitempty"`
}

// HelperBrowser is one browser the extension can be added to.
type HelperBrowser struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Connected bool   `json:"connected"`
	// Manual is the path to add the extension by hand in developer mode
	// (Chromium "Load unpacked", Firefox about:debugging).
	Manual string `json:"manual"`
	// State is one of the HelperBrowser states.
	State string `json:"state"`
	// Reason says in one sentence where the browser stands and why;
	// Next is the one step the person takes next, empty when connected.
	Reason string `json:"reason"`
	Next   string `json:"next"`
}

// States of a HelperBrowser: the extension talks to Oni, is added but not
// talking yet, can be added by Oni, or can only be added by hand.
const (
	HelperBrowserConnected = "connected"
	HelperBrowserInstalled = "installed"
	HelperBrowserAvailable = "available"
	HelperBrowserManual    = "manual"
)

// Built-in action ids.
const (
	HelperActionTranslate   = "translate"
	HelperActionExplain     = "explain"
	HelperActionSummarize   = "summarize"
	HelperActionAnswer      = "answer"
	HelperActionExplainCode = "explain_code"
	HelperActionImprove     = "improve"
	HelperActionGrammar     = "grammar"
	HelperActionShorter     = "shorter"
	HelperActionLonger      = "longer"
	HelperActionReply       = "reply"
	// HelperActionAsk is a typed question about the text, answered by the
	// ask model.
	HelperActionAsk = "ask"
)

// Action modes, kinds, options and classes.
const (
	HelperModeRead  = "read"
	HelperModeWrite = "write"
	HelperModeBoth  = "both"

	HelperKindBuiltin = "builtin"
	HelperKindSaved   = "saved"

	HelperOptionLanguage = "language"
	HelperOptionTone     = "tone"

	// Classes say what Auto asks the Gate for: a light, quick model or a
	// strong one; standard lets the Gate decide.
	HelperClassLight    = "light"
	HelperClassStandard = "standard"
	HelperClassStrong   = "strong"
)

// HelperTones are the tones improve and reply accept.
var HelperTones = []string{"professional", "casual", "friendly", "confident", "direct"}

// HelperAction is one menu row.
type HelperAction struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Icon  string `json:"icon"`
	// Mode is read, write or both: where the row is offered.
	Mode string `json:"mode"`
	Kind string `json:"kind"`
	// Prompt is the template the action runs with: {{content}} is the
	// fenced selection, {{lang}} the language and {{tone}} the tone. For a
	// built-in row it is Override when the person rewrote it, else Default.
	Prompt string `json:"prompt"`
	// Default is a built-in row's own template and Override the person's
	// rewrite of it, "" for none; both are empty for a saved row.
	Default  string `json:"default"`
	Override string `json:"override"`
	// Options are what the row asks for first: language, tone.
	Options []string `json:"options"`
	// Class is what Auto asks the Gate for.
	Class string `json:"class"`
	// Replaces says the answer is a replacement for the selection, so the
	// window offers Replace.
	Replaces bool `json:"replaces"`
}

// HelperActionsResult is the whole menu, built-in rows first.
type HelperActionsResult struct {
	Actions []HelperAction `json:"actions"`
}

// HelperActionSaveArgs keeps a typed question as a menu row; with ID, the
// saved row of that id is changed in place.
type HelperActionSaveArgs struct {
	ID     string `json:"id,omitempty"`
	Title  string `json:"title"`
	Prompt string `json:"prompt"`
	Mode   string `json:"mode"`
}

// HelperContext is where the selection came from.
type HelperContext struct {
	App   string `json:"app"`
	URL   string `json:"url"`
	Title string `json:"title"`
	Host  string `json:"host,omitempty"`
	Page  bool   `json:"page,omitempty"`
	// Mode is read or write.
	Mode string `json:"mode"`
	// Source is how the text was read: browser, atspi, primary or clipboard.
	Source string `json:"source"`
}

// HelperRunArgs starts an answer. A new thread names an Action (or a
// Prompt for a typed question) and the Text; a follow-up names the Thread
// and the Prompt; a regenerate names the Thread and sets Regenerate; an
// edit names the Thread, sets Edit and gives the last question again in
// new words, replacing it and its answer.
type HelperRunArgs struct {
	Action   string        `json:"action"`
	Prompt   string        `json:"prompt"`
	Text     string        `json:"text"`
	Context  HelperContext `json:"context"`
	Language string        `json:"language"`
	Tone     string        `json:"tone"`
	// Model overrides the helper's own model for this run; "" uses it.
	Model      string `json:"model"`
	Thread     string `json:"thread"`
	Regenerate bool   `json:"regenerate"`
	Edit       bool   `json:"edit,omitempty"`
	// Images are pictures the question is about (a screen or a region):
	// PNG or JPEG, at most HelperImagesMax of HelperImageMax bytes,
	// on a new thread or a follow-up. Only a model that reads pictures
	// answers; Auto picks one.
	Images []HelperImage `json:"images,omitempty"`
	// App makes a new thread a job in that app: the question is sent as typed,
	// with the app's tools. Follow-ups keep it.
	App *HelperApp `json:"app,omitempty"`
	// Wait keeps the call open until the run ends: every HelperEvent also
	// goes to the caller as a call event named TopicHelper, and closing the
	// connection stops the run. ryoni helper run waits.
	Wait bool `json:"wait,omitempty"`
}

// Bounds of a run's pictures.
const (
	HelperImagesMax = 1
	HelperImageMax  = 2 << 20
)

// HelperImage is one picture; Data travels as base64 in JSON.
type HelperImage struct {
	Mime string `json:"mime"`
	Data []byte `json:"data"`
}

// HelperRunResult names the run started and the thread it belongs to.
type HelperRunResult struct {
	Run    string `json:"run"`
	Thread string `json:"thread"`
}

// Kinds of HelperEvent.
const (
	HelperEventStart    = "start"
	HelperEventDelta    = "delta"
	HelperEventDone     = "done"
	HelperEventError    = "error"
	HelperEventApproval = "approval"
	HelperEventTool     = "tool"
	// HelperEventCredits tells Asks, while the answer is written.
	HelperEventCredits = "credits"
	HelperEventPlan    = "plan"
	HelperEventShow    = "show"
)

// HelperEvent is one step of a run on TopicHelper. Delta carries the next
// piece of text; done carries the whole answer, the model and provider
// that gave it and the tokens it cost; error carries a sentence and a
// code (cancelled when the person stopped it). Model and Provider are ids,
// ModelName and ProviderName what to show: on start the model asked for
// ("Auto" and "Oni" for Auto or a route), and start comes again when Ryoni
// says which one it opened; on done the one that answered.
type HelperEvent struct {
	Run          string `json:"run"`
	Thread       string `json:"thread"`
	Kind         string `json:"kind"`
	Text         string `json:"text,omitempty"`
	Model        string `json:"model,omitempty"`
	Provider     string `json:"provider,omitempty"`
	ModelName    string `json:"modelName,omitempty"`
	ProviderName string `json:"providerName,omitempty"`
	Tokens       int    `json:"tokens,omitempty"`
	Error        string `json:"error,omitempty"`
	Code         string `json:"code,omitempty"`
	// Plan and Show come with the events of those kinds.
	Plan *HelperPlan `json:"plan,omitempty"`
	Show *HelperShow `json:"show,omitempty"`
	// Asks comes with a "credits" event: what is left of the free asks, told while the answer is written.
	Asks *HelperAsks `json:"asks,omitempty"`
}

// HelperContinueResult is the Ryoni chat the thread went on in.
type HelperContinueResult struct {
	Chat string `json:"chat"`
}

// HelperSource is where an excerpt was kept from.
type HelperSource struct {
	App   string `json:"app"`
	URL   string `json:"url"`
	Title string `json:"title"`
}

// HelperKeepArgs keeps a piece of text.
type HelperKeepArgs struct {
	Text   string       `json:"text"`
	Source HelperSource `json:"source"`
}

// HelperExcerpt is one kept piece of text, scrubbed and redacted.
type HelperExcerpt struct {
	ID     string       `json:"id"`
	Text   string       `json:"text"`
	Source HelperSource `json:"source"`
	// At is when it was kept, in unix milliseconds.
	At int64 `json:"at"`
}

// HelperExcerptsResult is every excerpt, newest first.
type HelperExcerptsResult struct {
	Excerpts []HelperExcerpt `json:"excerpts"`
}

// HelperApp names the app a thread asks. Context is what the app's button
// sent; only the app's own tool server reads its data.
type HelperApp struct {
	ID      string          `json:"app"`
	Context json.RawMessage `json:"context"`
}

// HelperPlan is a change an app has worked out and not yet made.
type HelperPlan struct {
	ID    string          `json:"id"`
	Title string          `json:"title"`
	Yes   string          `json:"yes"`
	Rows  []HelperPlanRow `json:"rows"`
	Total int             `json:"total"`
	Note  string          `json:"note"`
	// Warn says the note is a warning, not just a word about the plan.
	Warn  bool `json:"warn"`
	Drawn bool `json:"drawn"`
}

type HelperPlanRow struct {
	Label string `json:"label"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// HelperShow is what a tool found, for the person to open.
type HelperShow struct {
	Title string           `json:"title"`
	Items []HelperShowItem `json:"items"`
	// Note is what the app says about the model, such as that it cannot change anything.
	Note string `json:"note,omitempty"`
}

type HelperShowItem struct {
	Label  string `json:"label"`
	Detail string `json:"detail"`
	Target string `json:"target"`
}

// HelperStep is one thing a job in an app did: a tool it used, the plan it
// ended with, or something to show.
type HelperStep struct {
	Tool string
	Plan *HelperPlan
	Show *HelperShow
}

var helperID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// HelperIDValid holds for a plan id and an undo receipt.
func HelperIDValid(id string) bool { return helperID.MatchString(id) }

// HelperWords holds for a line a person can be shown: bounded in characters,
// valid UTF-8 and free of control characters.
func HelperWords(text string, least, most int) bool {
	n := utf8.RuneCountInString(text)
	return n >= least && n <= most && utf8.ValidString(text) && (least == 0 || strings.TrimSpace(text) != "") &&
		strings.IndexFunc(text, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }) < 0
}

func (p *HelperPlan) Valid() bool {
	if !HelperIDValid(p.ID) || !HelperWords(p.Title, 1, 80) || !HelperWords(p.Yes, 1, 24) || !HelperWords(p.Note, 0, 300) ||
		len(p.Rows) > 50 || p.Total < len(p.Rows) {
		return false
	}
	for _, row := range p.Rows {
		if !HelperWords(row.Label, 1, 300) || !HelperWords(row.From, 0, 300) || !HelperWords(row.To, 0, 300) {
			return false
		}
	}
	return true
}

func (s *HelperShow) Valid() bool {
	if !HelperWords(s.Title, 0, 80) || !HelperWords(s.Note, 0, 200) || len(s.Items) > 20 {
		return false
	}
	for _, item := range s.Items {
		if !HelperWords(item.Label, 1, 200) || !HelperWords(item.Detail, 0, 200) || !HelperWords(item.Target, 1, 1024) {
			return false
		}
	}
	return true
}
