package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"ryoku/oni/internal/engine"
	"ryoku/oni/internal/gate"
	"ryoku/oni/internal/wm"
)

// A fake Ryoni engine and a fake app command. "mode" picks what the engine
// answers, "apply" what the app does when told to.
const askEngineScript = `#!/bin/sh
dir=$(dirname "$0")
case "$2" in
apps) printf '[{"id":"settings","name":"Settings","oni":"lightbulb","window":"ryoku-hub","command":["%s/app"]},{"id":"files","name":"Ryofiles","oni":"cat","window":"ryofiles","command":["%s/app"],"noContext":true}]\n' "$dir" "$dir"; exit 0 ;;
models) cat "$dir/models" 2>/dev/null || echo '[]'; exit 0 ;;
esac
n=$(ls "$dir" | grep -c '^in-')
cat > "$dir/in-$n"
plan='{"plan":{"id":"p_1","title":"Hide the bar","yes":"Hide","rows":[{"label":"Bar on DELL","from":"On","to":"Off"}],"total":1,"note":"","drawn":false}}'
case $(cat "$dir/mode" 2>/dev/null) in
words) echo '{"delta":"There is no such setting."}' ;;
ember*) grep -q '"names":true' "$dir/in-$n" && echo '{"from":"Ryoku Ember · your plan"}'; case $(cat "$dir/mode") in
	*fail) echo '{"error":"No connection to the model."}'; exit 1 ;;
	*hang) : > "$dir/started"; exec /bin/sleep 30 ;;
	esac; echo '{"delta":"There is no such setting."}' ;;
fail) echo '{"error":"No connection to the model."}'; exit 1 ;;
show) echo '{"tool":"settings_show","ok":true}'; echo '{"show":{"title":"1 setting","items":[{"label":"Bar","detail":"Displays","target":"displays/bar"}],"note":"This model can show settings, not change them."}}' ;;
found) echo '{"show":{"title":"1 setting","items":[{"label":"Bar","detail":"Displays","target":"displays/bar"}]}}'; echo "$plan" ;;
old) echo '{"error":"Update Settings to ask it for things.","code":"app-old"}'; exit 1 ;;
badplan) echo '{"plan":{"id":"p 1","title":"x","yes":"Go","rows":[],"total":0}}' ;;
planhang) echo "$plan"; : > "$dir/started"; exec /bin/sleep 30 ;;
planwait) echo "$plan"; while [ ! -e "$dir/go" ]; do /bin/sleep 0.05; done ;;
*) echo '{"tool":"settings_find","ok":true}'; echo '{"tool":"settings_plan","ok":true}'; echo "$plan" ;;
esac
echo '{"done":true}'
`

const askAppScript = `#!/bin/sh
dir=$(dirname "$0")
printf '%s\n' "$*" >> "$dir/app-calls"
mode=$(cat "$dir/apply" 2>/dev/null)
case "$1" in
context) cat "$dir/context" 2>/dev/null || exit 1 ;;
apply)
	echo '{"progress":{"done":1,"total":2,"text":"Bar"}}'
	case "$mode" in
	stale) echo '{"ok":false,"code":"stale","said":"Settings changed since the preview. Nothing was changed.","undo":""}'; exit 1 ;;
	gone) echo '{"ok":false,"code":"gone","said":"unknown plan","undo":""}'; exit 1 ;;
	partial) echo '{"ok":false,"code":"failed","said":"One setting changed.","undo":"r_part"}'; exit 1 ;;
	garbage) echo 'not json'; exit 0 ;;
	lying) echo '{"ok":true,"said":"Done","undo":"r_1"}'; exit 1 ;;
	long) printf '{"ok":true,"said":"'; head -c 100000 /dev/zero | tr '\0' x; echo '","undo":"r_long"}' ;;
	allow) echo words > "$dir/mode"; echo '{"ok":true,"said":"Allowed. Ask again","undo":"","again":true}' ;;
	forgot) echo '{"ok":true,"said":"Bar hidden","undo":"r_1"}' ;;
	named) printf '{"ok":true,"said":"Moved to %s/Pictures and /run/media/marta/STICK","undo":"r_1"}\n' "$HOME" ;;
	denied) printf '{"ok":false,"code":"failed","said":"Not changed: open %s/x: denied","undo":""}\n' "$HOME"; exit 1 ;;
	control) printf '{"ok":true,"said":"Done\\u001b[2J","undo":"r_c"}\n' ;;
	huge) head -c 200000 /dev/zero | tr '\0' x; echo ;;
	slow) trap 'echo "{\"ok\":false,\"code\":\"failed\",\"said\":\"Stopped halfway.\",\"undo\":\"r_half\"}"; exit 1' TERM
		: > "$dir/applying"; while :; do /bin/sleep 0.05; done ;;
	wait) : > "$dir/applying"; while [ ! -e "$dir/go" ]; do /bin/sleep 0.05; done; echo '{"ok":true,"said":"Bar hidden","undo":"r_1"}' ;;
	*) echo '{"ok":true,"said":"Bar hidden","undo":"r_1"}' ;;
	esac ;;
show) [ -e "$dir/back" ] || exit 2; printf '{"id":"%s","state":"back","rows":[]}\n' "$(cat "$dir/back")" ;;
undo)
	[ "$mode" = stuck ] && { echo '{"ok":false,"code":"failed","said":"Settings did not open.","undo":"r_1"}'; exit 1; }
	[ "$mode" = forgot ] && { echo '{"ok":false,"code":"gone","said":"This cannot be put back any more.","undo":""}'; exit 1; }
	echo '{"ok":true,"said":"Put back","undo":""}' ;;
esac
`

type askFake struct{ dir string }

func (f askFake) set(t *testing.T, name, value string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

// sent is what each model call was given, oldest first.
func (f askFake) sent(t *testing.T) (all []string) {
	t.Helper()
	for i := 0; ; i++ {
		body := f.read("in-" + strconv.Itoa(i))
		if body == "" {
			return all
		}
		all = append(all, body)
	}
}

func (f askFake) read(name string) string {
	b, _ := os.ReadFile(filepath.Join(f.dir, name))
	return string(b)
}

func (f askFake) waitFor(t *testing.T, name, part string) {
	t.Helper()
	busWaitFor(t, name+" "+part, func() bool {
		_, err := os.Stat(filepath.Join(f.dir, name))
		return err == nil && strings.Contains(f.read(name), part)
	})
}

func newAskTest(t *testing.T) (*daemon, *oniHelper, askFake) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("ONI_HELPER_MODEL", "")
	t.Setenv("ONI_HELPER_API_KEY", "")
	d, h := newOniHelperTest(t, true)
	f := askFake{dir: t.TempDir()}
	for name, body := range map[string]string{"ryoku-ryoni-engine": askEngineScript, "app": askAppScript} {
		if err := os.WriteFile(filepath.Join(f.dir, name), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", f.dir+":"+stubBin+":/usr/bin:/bin")
	e := engine.New()
	t.Cleanup(func() {
		h.configure(false, nil)
		h.bg.Wait()
		e.Close()
	})
	d.engine = e
	h.focused = func() oniHelperWindow {
		return oniHelperWindow{App: "ryoku-hub", Pid: 7, Output: "DP-1", X: 100, Y: 50, Placed: true}
	}
	h.readText = func(bool) (string, error) { return "", errors.New("nothing") }
	return d, h, f
}

func askPage(f oniHelperFrame) oniHelperPage {
	if len(f.Pages) == 0 {
		return oniHelperPage{}
	}
	return f.Pages[len(f.Pages)-1]
}

func askState(t *testing.T, h *oniHelper, state string) oniHelperPage {
	t.Helper()
	f := oniHelperWaitFrame(t, h, "plan "+state, func(f oniHelperFrame) bool {
		p := askPage(f)
		return p.State == "done" && p.Plan != nil && p.Plan.State == state
	})
	return askPage(f)
}

// askPlanned opens the box and asks until the plan waits.
func askPlanned(t *testing.T, d *daemon, h *oniHelper) {
	t.Helper()
	if _, err := oniHelperCall(t, d, "ask", `{"app":"settings","context":{"where":"Displays","data":{"page":"displays"}}}`); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "run", `{"prompt":"hide the bar on my second screen"}`); err != nil {
		t.Fatal(err)
	}
	askState(t, h, "waiting")
}

func decide(t *testing.T, d *daemon, yes bool) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"plan": "p_1", "yes": yes})
	if _, err := oniHelperCall(t, d, "decide", string(body)); err != nil {
		t.Fatal(err)
	}
}

// The bubble lines up with the button inside the app's window, so the UI has to
// know where that window is. Selected text and an unplaced window have none.
func TestAskTellsWhereTheWindowIs(t *testing.T) {
	d, h, _ := newAskTest(t)
	d.wmMu.Lock()
	d.wmOutputs = []wm.Output{{Name: "DP-1", X: 1920, Width: 1920, Height: 1200, Scale: 1}}
	d.wmMu.Unlock()
	var state wm.Snapshot
	if err := json.Unmarshal([]byte(`{"focusedOutput":"DP-1","outputs":[{"name":"DP-1","activeWorkspace":"1"}],"windows":[{"appId":"ryoku-hub","workspace":"1","output":"DP-1","pid":7,"x":2240,"y":200,"width":1280,"height":800,"placed":true}]}`), &state); err != nil {
		t.Fatal(err)
	}
	win := oniHelperWindowFromState(state)
	h.focused = func() oniHelperWindow { return win }
	ask := func(context string) oniHelperAnchor {
		if _, err := oniHelperCall(t, d, "ask", `{"app":"settings","context":`+context+`}`); err != nil {
			t.Fatal(err)
		}
		return oniHelperTopicFrame(t, h).Anchor
	}
	button := `{"button":{"x":1192,"y":11,"w":36,"h":36}}`
	got := ask(button)
	if got.Rect == nil || got.Rect.X != 1512 || got.Within == nil || *got.Within != (oniHelperRect{X: 320, Y: 200, W: 1280, H: 800}) {
		t.Fatalf("placed window: %+v %+v", got.Rect, got.Within)
	}
	if got := ask(`{}`); got.Within != nil {
		t.Fatalf("no button: %+v", got.Within)
	}
	win.Placed = false
	if got := ask(button); got.Within != nil {
		t.Fatalf("unplaced window: %+v", got.Within)
	}
	win.Placed = true
	ext := &oniTextExtents{window: oniHelperRect{X: 10, Y: 20, W: 50, H: 15}}
	ext.screen = ext.window
	if got := h.extentsAnchor(win, ext); got.Rect == nil || got.Within != nil {
		t.Fatalf("selected text: %+v %+v", got.Rect, got.Within)
	}
}

// Without Ember and with no model chosen, a typed question goes to the ready
// model whose name the box shows. A one-press action names none, so nothing of
// the selection may leave.
func TestWithoutEmberATypedQuestionGoesToAReadyModel(t *testing.T) {
	hub := func(t *testing.T, f askFake, state string) {
		body := "#!/bin/sh\ncase \"$*\" in\n*ember*) echo '{\"connected\":" + state + "}' ;;\n*) echo '{\"state\":\"signed_out\"}' ;;\nesac\n"
		if err := os.WriteFile(filepath.Join(f.dir, "ryoku-hub"), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	const auto = `{"harness":"ryoni","provider":"pool","model":"auto","name":"Ryoni Auto","group":"ryoni","default":true,"why":%s}`
	const ember = `{"harness":"ryoni","provider":"ember","model":"ember","name":"Ryoku Ember","group":"ember"}`
	const pi = `{"harness":"pi","provider":"acme","model":"big","name":"Big","group":"pi"},{"harness":"pi","provider":"acme","model":"small","name":"Small","group":"pi","default":true}`
	const here = `{"harness":"omp","provider":"ollama","model":"near","name":"Near","group":"omp","default":true,"local":true}`
	list := func(why string) string {
		return "[" + strings.Replace(auto, "%s", why, 1) + "," + ember + "," + pi + "]"
	}
	reload := func(h *oniHelper) *oniHelperModel {
		h.mu.Lock()
		epoch := h.epoch
		h.mu.Unlock()
		h.reloadMenu(epoch)
		return oniHelperTopicFrame(t, h).Status.Instead
	}
	for _, c := range []struct{ name, models, ember, saved, want string }{
		{"auto first", list(`""`), "false", "", "ryoni/pool/auto"},
		{"then the default of Pi", list(`"Connect a free provider in Ryoni"`), "false", "", "pi/acme/small"},
		{"one on this computer last", "[" + here + "," + pi + "]", "false", "", "pi/acme/small"},
		{"one on this computer alone", "[" + here + "]", "false", "", "omp/ollama/near"},
		{"nothing ready", "[" + ember + "]", "false", "", ""},
		{"Ember works", list(`""`), `true,"active":true`, "", ""},
		{"the month is used up", list(`""`), `true,"reason":"limit_reached"`, "", ""},
		{"no plan", list(`""`), `true,"reason":"not_entitled"`, "", "ryoni/pool/auto"},
		{"the person chose Ember", list(`""`), "false", `{"harness":"ryoni","provider":"ember","model":"ember"}`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, h, fake := newAskTest(t)
			fake.set(t, "models", c.models)
			hub(t, fake, c.ember)
			if c.saved != "" {
				if err := d.settings.patch("oni.helper.target", json.RawMessage(c.saved)); err != nil {
					t.Fatal(err)
				}
			}
			got := ""
			if m := reload(h); m != nil {
				got = m.ID
			}
			if got != c.want {
				t.Fatalf("instead %q, want %q", got, c.want)
			}
		})
	}

	d, h, fake := newAskTest(t)
	fake.set(t, "models", list(`""`))
	fake.set(t, "mode", "words")
	hub(t, fake, "false")
	h.focused = func() oniHelperWindow { return oniHelperWindow{App: "org.example.Editor", Output: "DP-1"} }
	h.readText = func(bool) (string, error) { return "a private sentence", nil }
	if _, err := oniHelperCall(t, d, "toggle", ""); err != nil {
		t.Fatal(err)
	}
	reload(h)
	if _, err := oniHelperCall(t, d, "run", `{"action":"explain"}`); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "the one-press action's end", func(f oniHelperFrame) bool { return askPage(f).State == "error" || askPage(f).State == "done" })
	for _, sent := range fake.sent(t) {
		if !strings.Contains(sent, `"provider":"ember"`) {
			t.Fatalf("a one-press action went to a model nobody saw: %s", sent)
		}
	}
	if _, err := oniHelperCall(t, d, "run", `{"action":"ask","prompt":"What is this?"}`); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "the typed question's answer", func(f oniHelperFrame) bool { return askPage(f).State == "done" })
	sent := fake.sent(t)
	if last := sent[len(sent)-1]; !strings.Contains(last, `"model":"auto"`) || !strings.Contains(last, "private sentence") {
		t.Fatalf("typed question: %s", last)
	}
	if saved := d.settings.read("oni.helper.target"); saved != nil {
		t.Fatalf("the ready model was saved: %v", saved)
	}
}

// The state is read again after a failed answer. With the network gone the
// account cannot be read either: the model that was named still stays.
func TestAReadyModelThatFailedKeepsTheNextWords(t *testing.T) {
	const models = `[{"harness":"ryoni","provider":"pool","model":"auto","name":"Ryoni Auto","default":true,"why":""},{"harness":"ryoni","provider":"ember","model":"ember","name":"Ryoku Ember"}]`
	steps := map[string][2]string{
		"retry":     {"regenerate", `{}`},
		"follow-up": {"followup", `{"prompt":"and this?"}`},
		"reopened":  {"run", `{"action":"ask","prompt":"once more"}`},
	}
	for after, body := range map[string]string{
		"no plan":    `echo '{"connected":true,"reason":"not_entitled"}'`,
		"no network": `exit 1`,
	} {
		for name, step := range steps {
			t.Run(name+", "+after, func(t *testing.T) {
				d, h, fake := newAskTest(t)
				hub := func(body string) {
					if err := os.WriteFile(filepath.Join(fake.dir, "ryoku-hub"), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
						t.Fatal(err)
					}
				}
				call := func(method, args string) {
					if _, err := oniHelperCall(t, d, method, args); err != nil {
						t.Fatal(method, err)
					}
				}
				hub(`echo '{"connected":true,"reason":"not_entitled"}'`)
				fake.set(t, "models", models)
				fake.set(t, "mode", "words")
				call("ask", `{"app":"settings","context":{}}`)
				oniHelperWaitFrame(t, h, "the ready model", func(f oniHelperFrame) bool { return f.Status.Instead != nil })
				call("run", `{"action":"ask","prompt":"make it bigger"}`)
				oniHelperWaitFrame(t, h, "an answer", func(f oniHelperFrame) bool { return askPage(f).State == "done" })
				hub(body)
				fake.set(t, "mode", "fail")
				call("followup", `{"prompt":"bigger still"}`)
				oniHelperWaitFrame(t, h, "the failure, then the state read again", func(f oniHelperFrame) bool {
					return askPage(f).State == "error" && (after == "no plan" || f.Status.Why != "Ember needs a Ryoku Ember plan")
				})
				h.refreshStatus(h.epoch, h.runGen)
				if m := oniHelperTopicFrame(t, h).Status.Instead; m == nil || m.Name != "Ryoni Auto" {
					t.Errorf("the window names %+v after the failure", m)
				}
				fake.set(t, "mode", "words")
				if name == "reopened" {
					call("dismiss", "")
					call("ask", `{"app":"settings","context":{}}`)
				}
				before := len(fake.sent(t))
				call(step[0], step[1])
				oniHelperWaitFrame(t, h, "the next answer", func(f oniHelperFrame) bool { return askPage(f).State == "done" })
				sent := fake.sent(t)
				if len(sent) <= before {
					t.Fatal("nothing was asked")
				}
				for _, s := range sent {
					if strings.Contains(s, `"provider":"ember"`) {
						t.Fatalf("words went to Ember: %.120s", s)
					}
				}
			})
		}
	}
}

// An open answer has the model's name in sight, so Retry goes there, also for a
// one-press action whose first answer was Ember's.
func TestRetryGoesToTheModelTheOpenAnswerNames(t *testing.T) {
	const models = `[{"harness":"ryoni","provider":"pool","model":"auto","name":"Ryoni Auto","default":true,"why":""},{"harness":"ryoni","provider":"ember","model":"ember","name":"Ryoku Ember"}]`
	const plan, auto = `echo '{"connected":true,"active":true}'`, "ryoni/pool/auto"
	const signedOut = `case "$*" in *ember*) echo '{"connected":false}' ;; *) echo '{"state":"signed_out"}' ;; esac`
	for _, c := range []struct{ name, hub, shown, goes, refused string }{
		{"the plan ended", `echo '{"connected":true,"reason":"not_entitled"}'`, auto, `"model":"auto"`, ""},
		{"not signed in", signedOut, auto, `"model":"auto"`, ""},
		{"a plan", plan, "ryoni/ember/ember", `"provider":"ember"`, ""},
		{"the name changed as it was pressed", signedOut, "ryoni/ember/ember", "", "The model is now Ryoni Auto. Ask again to use it."},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, h, fake := newAskTest(t)
			fake.set(t, "models", models)
			fake.set(t, "mode", "words")
			askHub(t, fake, plan)
			h.readText = func(bool) (string, error) { return "a private sentence", nil }
			if _, err := oniHelperCall(t, d, "toggle", ""); err != nil {
				t.Fatal(err)
			}
			h.reloadMenu(h.epoch)
			if _, err := oniHelperCall(t, d, "run", `{"action":"explain","shown":"ryoni/ember/ember"}`); err != nil {
				t.Fatal(err)
			}
			done := func(what string, pages int) {
				oniHelperWaitFrame(t, h, what, func(f oniHelperFrame) bool { return len(f.Pages) == pages && askPage(f).State == "done" })
			}
			done("Ember's answer", 1)
			askHub(t, fake, c.hub)
			h.reloadMenu(h.epoch)
			before := len(fake.sent(t))
			_, err := oniHelperCall(t, d, "regenerate", `{"shown":"`+c.shown+`"}`)
			if c.refused != "" {
				if err == nil || err.Error() != c.refused || len(fake.sent(t)) != before {
					t.Fatalf("%v, %d sent", err, len(fake.sent(t))-before)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			done("the next answer", 2)
			sent := fake.sent(t)[before:]
			if len(sent) != 1 || !strings.Contains(sent[0], c.goes) {
				t.Fatalf("%d sent, want one to %s: %.200s", len(sent), c.goes, sent)
			}
		})
	}
}

// Ryoni Auto is a choice, not a model: the line under the answer names who gave it.
func TestAnAnswerIsSignedByTheModelThatGaveIt(t *testing.T) {
	const models = `[{"harness":"ryoni","provider":"pool","model":"auto","name":"Ryoni Auto","default":true,"why":""}]`
	for _, app := range []bool{false, true} {
		for _, c := range []struct{ mode, state, name, by string }{
			{"ember", "done", "Ryoku Ember", "your plan"},
			{"emberfail", "error", "Ryoku Ember", "your plan"},
			{"emberhang", "cancelled", "Ryoku Ember", "your plan"},
			{"words", "done", "Ryoni Auto", "pool"},
		} {
			t.Run(fmt.Sprintf("%s app=%v", c.mode, app), func(t *testing.T) {
				d, h, fake := newAskTest(t)
				fake.set(t, "models", models)
				fake.set(t, "mode", c.mode)
				askHub(t, fake, `echo '{"state":"signed_out"}'`)
				h.readText = func(bool) (string, error) { return "a private sentence", nil }
				call := func(op, args string) {
					t.Helper()
					if _, err := oniHelperCall(t, d, op, args); err != nil {
						t.Fatal(op, err)
					}
				}
				signed := func(pages int) {
					t.Helper()
					if c.mode == "emberhang" {
						oniHelperWaitFrame(t, h, "the name while it writes", func(f oniHelperFrame) bool {
							return len(f.Pages) == pages && askPage(f).ModelName == c.name && askPage(f).State != "cancelled"
						})
						call("cancel", "")
					}
					page := askPage(oniHelperWaitFrame(t, h, c.state, func(f oniHelperFrame) bool { return len(f.Pages) == pages && askPage(f).State == c.state }))
					if page.ModelName != c.name || page.ProviderName != c.by {
						t.Fatalf("answer %d is signed %q · %q, want %q · %q", pages, page.ModelName, page.ProviderName, c.name, c.by)
					}
				}
				choose := func() {
					h.reloadMenu(h.epoch)
					call("setTarget", `{"harness":"ryoni","provider":"pool","model":"auto"}`)
				}
				if app {
					call("ask", `{"app":"settings"}`)
					choose()
					call("run", `{"prompt":"where is the bar"}`)
				} else {
					call("toggle", "")
					choose()
					call("run", `{"action":"explain"}`)
				}
				signed(1)
				if c.mode != "emberhang" {
					call("regenerate", "{}")
					signed(2)
				}
			})
		}
	}
}

// The name in the window can change in the moment of sending: the words then
// go nowhere, not to the new one.
func TestWordsOnlyGoToTheModelTheWindowNamed(t *testing.T) {
	d, h, fake := newAskTest(t)
	if err := os.WriteFile(filepath.Join(fake.dir, "ryoku-hub"), []byte("#!/bin/sh\necho '{\"connected\":true,\"reason\":\"not_entitled\"}'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	fake.set(t, "models", `[{"harness":"ryoni","provider":"pool","model":"auto","name":"Ryoni Auto","default":true,"why":""}]`)
	fake.set(t, "mode", "words")
	h.readText = func(bool) (string, error) { return "a private sentence", nil }
	const auto, ember = `"ryoni/pool/auto"`, `"ryoni/ember/ember"`
	for _, open := range []string{"ask", "toggle"} {
		if _, err := oniHelperCall(t, d, open, `{"app":"settings","context":{}}`); err != nil {
			t.Fatal(err)
		}
		oniHelperWaitFrame(t, h, "the ready model", func(f oniHelperFrame) bool { return f.Status.Instead != nil })
		for _, c := range []struct{ method, args string }{
			{"run", `{"action":"ask","prompt":"bigger","shown":%s}`},
			{"followup", `{"prompt":"bigger still","shown":%s}`},
			{"regenerate", `{"shown":%s}`},
		} {
			before := len(fake.sent(t))
			// an app's open bubble holds to its own name, tested below
			if open == "ask" && c.method != "run" {
				continue
			}
			if _, err := oniHelperCall(t, d, c.method, strings.Replace(c.args, "%s", ember, 1)); err == nil || !strings.HasPrefix(err.Error(), "The model is now Ryoni Auto.") {
				t.Fatalf("%s %s under another name: %v", open, c.method, err)
			}
			if _, err := oniHelperCall(t, d, c.method, strings.Replace(c.args, "%s", auto, 1)); err != nil {
				t.Fatal(open, c.method, err)
			}
			oniHelperWaitFrame(t, h, "the answer", func(f oniHelperFrame) bool { return askPage(f).State == "done" })
			if sent := fake.sent(t); len(sent) != before+1 || !strings.Contains(sent[before], `"model":"auto"`) {
				t.Fatalf("%s %s sent %d: %.200s", open, c.method, len(sent)-before, sent[len(sent)-1])
			}
		}
	}
}

// An app's bubble shows no model beside its answer, so it holds to the one
// named when its question was sent, whatever the account or the list says since.
func TestAnOpenBubbleHoldsToTheModelItNamed(t *testing.T) {
	const auto = `{"harness":"ryoni","provider":"pool","model":"auto","name":"Ryoni Auto","default":true,"why":%s}`
	const pi = `{"harness":"pi","provider":"acme","model":"small","name":"Small","default":true},{"harness":"ryoni","provider":"ember","model":"ember","name":"Ryoku Ember"}`
	list := func(why string) string { return "[" + strings.Replace(auto, "%s", why, 1) + "," + pi + "]" }
	for _, c := range []struct{ name, models, reason, now, goes string }{
		{"the account goes on hold", list(`""`), "account_on_hold", "Ryoku Ember", `"provider":"ember"`},
		{"Auto is switched off", list(`"Turned off in Ryoni"`), "not_entitled", "Small", `"model":"small"`},
	} {
		for _, step := range [][2]string{{"followup", `{"prompt":"and slower","shown":%s}`}, {"regenerate", `{"shown":%s}`}} {
			t.Run(c.name+", "+step[0], func(t *testing.T) {
				d, h, fake := newAskTest(t)
				hub := func(reason string) {
					body := "#!/bin/sh\necho '{\"connected\":true,\"reason\":\"" + reason + "\"}'\n"
					if err := os.WriteFile(filepath.Join(fake.dir, "ryoku-hub"), []byte(body), 0o700); err != nil {
						t.Fatal(err)
					}
				}
				hub("not_entitled")
				fake.set(t, "models", list(`""`))
				fake.set(t, "mode", "words")
				if _, err := oniHelperCall(t, d, "ask", `{"app":"settings","context":{}}`); err != nil {
					t.Fatal(err)
				}
				oniHelperWaitFrame(t, h, "the ready model", func(f oniHelperFrame) bool { return f.Status.Instead != nil })
				if _, err := oniHelperCall(t, d, "run", `{"action":"ask","prompt":"make it bigger","shown":"ryoni/pool/auto"}`); err != nil {
					t.Fatal(err)
				}
				oniHelperWaitFrame(t, h, "the answer", func(f oniHelperFrame) bool { return askPage(f).State == "done" })
				hub(c.reason)
				fake.set(t, "models", c.models)
				h.reloadMenu(h.epoch)
				// what the window names follows the state, as it does on screen
				f := oniHelperTopicFrame(t, h)
				shown := f.Model
				if f.Status.Instead != nil {
					shown = f.Status.Instead.ID
				}
				args := strings.Replace(step[1], "%s", `"`+shown+`"`, 1)
				if _, err := oniHelperCall(t, d, step[0], args); err == nil || !strings.Contains(err.Error(), c.now) {
					t.Fatalf("not refused under the new name: %v", err)
				}
				if n := len(fake.sent(t)); n != 1 {
					t.Fatalf("%d questions sent", n)
				}
				// told the name, the person can still send it there
				if _, err := oniHelperCall(t, d, step[0], args); err != nil {
					t.Fatal(err)
				}
				oniHelperWaitFrame(t, h, "the next answer", func(f oniHelperFrame) bool { return askPage(f).State == "done" })
				if sent := fake.sent(t); len(sent) != 2 || !strings.Contains(sent[1], c.goes) {
					t.Fatalf("sent: %.200s", sent[len(sent)-1])
				}
			})
		}
	}
}

func TestTheNewerReadingOfTheAccountHolds(t *testing.T) {
	d, h, fake := newAskTest(t)
	fake.set(t, "models", `[{"harness":"pi","provider":"acme","model":"late","name":"Late"}]`)
	// opening asks twice, for the list and then for the state. That second one is
	// slow and still says no plan; a later one, on hold, is back before it
	body := `#!/bin/sh
cd "` + fake.dir + `"
if mkdir list 2>/dev/null; then
	echo '{"connected":true,"reason":"not_entitled"}'
elif mkdir slow 2>/dev/null; then
	while [ ! -e go ]; do /bin/sleep 0.02; done
	echo '{"connected":true,"reason":"not_entitled"}'
else
	echo '{"connected":true,"reason":"account_on_hold"}'
fi
`
	if err := os.WriteFile(filepath.Join(fake.dir, "ryoku-hub"), []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := oniHelperCall(t, d, "ask", `{"app":"settings","context":{}}`); err != nil {
		t.Fatal(err)
	}
	busWaitFor(t, "the first reading to start", func() bool { _, err := os.Stat(filepath.Join(fake.dir, "slow")); return err == nil })
	h.mu.Lock()
	epoch, gen := h.epoch, h.runGen
	h.mu.Unlock()
	h.refreshStatus(epoch, gen)
	held := func() string { return oniHelperTopicFrame(t, h).Status.Why }
	if !strings.Contains(held(), "on hold") {
		t.Fatalf("the second reading: %q", held())
	}
	fake.set(t, "go", "")
	oniHelperWaitFrame(t, h, "the first reading to end", func(f oniHelperFrame) bool { return strings.Contains(string(f.Models), "Late") })
	if !strings.Contains(held(), "on hold") {
		t.Fatalf("the older reading won: %q", held())
	}
}

func TestAskPlanYesAndPutBack(t *testing.T) {
	d, h, fake := newAskTest(t)
	h.readText = func(bool) (string, error) { return "a password on the clipboard", nil }
	context := `{"where":"Displays","about":"2 screens","question":"hide it","button":{"x":10,"y":4,"w":32,"h":32},"data":{"page":"displays"}}`
	if _, err := oniHelperCall(t, d, "ask", `{"app":"settings","context":`+context+`}`); err != nil {
		t.Fatal(err)
	}
	f := oniHelperTopicFrame(t, h)
	if f.Surface != "composer" || f.Ask == nil || f.Ask.Name != "Settings" || f.Ask.Oni != "lightbulb" || f.Ask.Where != "Displays" ||
		f.Ask.About != "2 screens" || f.Ask.Question != "hide it" || f.Copied != "" || f.Selection.Text != "" {
		t.Fatalf("ask frame: %+v", f)
	}
	if _, err := oniHelperCall(t, d, "run", `{"prompt":"hide the bar","context":["screen"]}`); err != nil {
		t.Fatal(err)
	}
	page := askState(t, h, "waiting")
	if page.Steps != 2 || page.Plan.Title != "Hide the bar" || page.Plan.Yes != "Hide" || page.Plan.Rows[0].To != "Off" || page.Undo {
		t.Fatalf("waiting page: %+v", page)
	}
	var sent struct {
		Messages []struct{ Role, Content string }
		Tools    struct {
			Kind, App string
			Context   json.RawMessage
		}
	}
	input := fake.read("in-0")
	if json.Unmarshal([]byte(input), &sent) != nil || sent.Tools.Kind != "app" || sent.Tools.App != "settings" ||
		len(sent.Messages) != 1 || sent.Messages[0].Content != "hide the bar" || !strings.Contains(string(sent.Tools.Context), `"page":"displays"`) ||
		strings.Contains(input, "password") {
		t.Fatalf("engine input: %s", input)
	}
	fake.set(t, "apply", "wait")
	decide(t, d, true)
	decide(t, d, true)
	progress := oniHelperWaitFrame(t, h, "progress", func(f oniHelperFrame) bool { return askPage(f).Progress != nil })
	if p := askPage(progress); p.Plan.State != "working" || p.Progress.Done != 1 || p.Progress.Total != 2 {
		t.Fatalf("working page: %+v", p)
	}
	decide(t, d, true)
	fake.set(t, "go", "")
	page = askState(t, h, "done")
	if page.Said != "Bar hidden" || !page.Undo || page.Progress != nil {
		t.Fatalf("done page: %+v", page)
	}
	decide(t, d, true)
	if calls := fake.read("app-calls"); calls != "apply p_1\n" {
		t.Fatalf("yes did not run once: %q", calls)
	}
	if _, err := oniHelperCall(t, d, "undoPlan", `{"plan":"p_1"}`); err != nil {
		t.Fatal(err)
	}
	page = askState(t, h, "undone")
	if page.Said != "Put back" || page.Undo || !strings.Contains(fake.read("app-calls"), "undo r_1\n") {
		t.Fatalf("undone page: %+v", page)
	}
	if _, err := oniHelperCall(t, d, "undoPlan", `{"plan":"p_1"}`); err == nil {
		t.Fatal("put back ran twice")
	}
	// the next question's model hears what was planned and what was decided
	fake.set(t, "mode", "words")
	if _, err := oniHelperCall(t, d, "followup", `{"prompt":"and the dock?"}`); err != nil {
		t.Fatal(err)
	}
	fake.waitFor(t, "in-1", "and the dock?")
	history := fake.read("in-1")
	for _, want := range []string{`"app":"settings"`, "[Plan shown: Hide the bar]", "The person said yes. Bar hidden", "The person had it put back. Put back"} {
		if !strings.Contains(history, want) {
			t.Fatalf("history lacks %q: %s", want, history)
		}
	}
}

func TestAskAgainAfterAYesThatAllowsAnAnswer(t *testing.T) {
	d, h, fake := newAskTest(t)
	fake.set(t, "apply", "allow")
	askPlanned(t, d, h)
	decide(t, d, true)
	f := oniHelperWaitFrame(t, h, "the question asked again", func(f oniHelperFrame) bool {
		p := askPage(f)
		return len(f.Pages) == 2 && p.State == "done" && p.Plan == nil
	})
	if p := askPage(f); p.Prompt != "hide the bar on my second screen" || p.Turn != 0 || p.Text != "There is no such setting." {
		t.Fatalf("asked again: %+v", p)
	}
	if calls := fake.read("app-calls"); strings.Count(calls, "apply") != 1 || strings.Contains(calls, "drop") {
		t.Fatalf("app calls: %s", calls)
	}
}

// The question asked again by itself is held to the model too; refused, the bubble says so.
func TestAskAgainByItselfSaysThatTheModelChanged(t *testing.T) {
	d, h, fake := newAskTest(t)
	fake.set(t, "apply", "allow")
	askPlanned(t, d, h)
	h.bg.Wait() // a list read earlier lands before the one below
	fake.set(t, "models", `[{"harness":"pi","provider":"local","model":"b","name":"B"}]`)
	h.reloadMenu(h.epoch)
	h.mu.Lock()
	h.frame.Model = "pi/local/b"
	h.mu.Unlock()
	decide(t, d, true)
	f := oniHelperWaitFrame(t, h, "the reason", func(f oniHelperFrame) bool { return f.Notice != "" })
	if f.Notice != "The model is now B. Ask again to use it." || len(f.Pages) != 1 {
		t.Fatalf("notice %q, %d pages", f.Notice, len(f.Pages))
	}
}

func TestAskPlanTakesThePlaceOfWhatWasFound(t *testing.T) {
	d, h, fake := newAskTest(t)
	fake.set(t, "mode", "found")
	askPlanned(t, d, h)
	if p := askPage(oniHelperTopicFrame(t, h)); p.Show != nil {
		t.Fatalf("the found list stays above the plan: %+v", p.Show)
	}
}

func TestAskWaitsForTheFocusOfABubbleThatJustClosed(t *testing.T) {
	d, h, _ := newAskTest(t)
	real, asked := h.focused, 0
	h.focused = func() oniHelperWindow {
		if asked++; asked < 3 {
			return oniHelperWindow{}
		}
		return real()
	}
	if _, err := oniHelperCall(t, d, "ask", `{"app":"settings","context":{"button":{"x":10,"y":4,"w":32,"h":32}}}`); err != nil {
		t.Fatal(err)
	}
	if asked < 3 {
		t.Fatalf("looked for the window %d times", asked)
	}
}

func TestAskNoAndNewQuestionDropThePlan(t *testing.T) {
	d, h, fake := newAskTest(t)
	askPlanned(t, d, h)
	decide(t, d, false)
	fake.waitFor(t, "app-calls", "drop p_1")
	if f := oniHelperTopicFrame(t, h); f.Surface != "none" || f.Ask != nil || f.Notice != "" {
		t.Fatalf("no left the box open: %+v", f)
	}
	if _, err := oniHelperCall(t, d, "decide", `{"plan":"p_1","yes":true}`); !errors.Is(err, errOniPlanGone) {
		t.Fatalf("a dropped plan took a yes: %v", err)
	}

	fake.set(t, "app-calls", "")
	askPlanned(t, d, h)
	fake.set(t, "mode", "words")
	if _, err := oniHelperCall(t, d, "followup", `{"prompt":"only on weekdays"}`); err != nil {
		t.Fatal(err)
	}
	fake.waitFor(t, "app-calls", "drop p_1")
	f := oniHelperWaitFrame(t, h, "words", func(f oniHelperFrame) bool { return len(f.Pages) == 2 && f.Pages[1].State == "done" })
	if f.Pages[0].Plan != nil || f.Pages[1].Text != "There is no such setting." {
		t.Fatalf("pages: %+v", f.Pages)
	}
	if history := fake.read("in-2"); !strings.Contains(history, "did not take that plan") {
		t.Fatalf("history: %s", history)
	}
	if strings.Contains(fake.read("app-calls"), "apply") {
		t.Fatal("something was applied")
	}
}

func TestAskDismissSwitchOffAndCancel(t *testing.T) {
	d, h, fake := newAskTest(t)
	askPlanned(t, d, h)
	h.dismiss()
	fake.waitFor(t, "app-calls", "drop p_1")

	// while working, the job finishes and says so in a notice with put back
	fake.set(t, "app-calls", "")
	fake.set(t, "apply", "wait")
	askPlanned(t, d, h)
	decide(t, d, true)
	fake.waitFor(t, "applying", "")
	h.dismiss()
	fake.set(t, "go", "")
	f := oniHelperWaitFrame(t, h, "notice", func(f oniHelperFrame) bool { return f.Notice != "" })
	if f.Notice != "Bar hidden" || !f.Undo || !f.PutBack || f.Surface != "none" || strings.Contains(fake.read("app-calls"), "drop") {
		t.Fatalf("notice: %+v %q", f, fake.read("app-calls"))
	}
	if _, err := oniHelperCall(t, d, "undo", `{}`); err != nil {
		t.Fatal(err)
	}
	fake.waitFor(t, "app-calls", "undo r_1")
	oniHelperWaitFrame(t, h, "put back", func(f oniHelperFrame) bool { return f.Notice == "Put back" && !f.Undo })

	// Stop sends SIGTERM and takes the app's last word
	fake.set(t, "apply", "slow")
	os.Remove(filepath.Join(fake.dir, "applying"))
	askPlanned(t, d, h)
	decide(t, d, true)
	fake.waitFor(t, "applying", "")
	if _, err := oniHelperCall(t, d, "cancel", `{}`); err != nil {
		t.Fatal(err)
	}
	page := askState(t, h, "failed")
	if page.Said != "Stopped halfway." || !page.Undo {
		t.Fatalf("cancelled page: %+v", page)
	}

	fake.set(t, "app-calls", "")
	askPlanned(t, d, h)
	h.configure(false, nil)
	fake.waitFor(t, "app-calls", "drop p_1")
}

func TestAskRunEndsDropPlans(t *testing.T) {
	d, h, fake := newAskTest(t)
	if _, err := oniHelperCall(t, d, "ask", `{"app":"settings"}`); err != nil {
		t.Fatal(err)
	}
	fake.set(t, "mode", "planhang")
	if _, err := oniHelperCall(t, d, "run", `{"prompt":"hide the bar"}`); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "plan", func(f oniHelperFrame) bool { return askPage(f).Plan != nil })
	if _, err := oniHelperCall(t, d, "cancel", `{}`); err != nil {
		t.Fatal(err)
	}
	fake.waitFor(t, "app-calls", "drop p_1")
	f := oniHelperTopicFrame(t, h)
	if p := askPage(f); p.State != "cancelled" || p.Plan != nil {
		t.Fatalf("cancelled: %+v", p)
	}
}

func TestAskRefusalsFromTheApp(t *testing.T) {
	d, h, fake := newAskTest(t)
	for mode, want := range map[string]struct{ code, said string }{
		"stale":   {"stale", "Settings changed since the preview. Nothing was changed."},
		"gone":    {"gone", "This plan is too old. Ask again."},
		"partial": {"failed", "One setting changed."},
		"garbage": {"failed", "Settings did not say what it did. Check it before you try again."},
		"lying":   {"failed", "Settings did not say what it did. Check it before you try again."},
		"control": {"failed", "Settings did not say what it did. Check it before you try again."},
		"huge":    {"failed", "Settings did not say what it did. Check it before you try again."},
	} {
		fake.set(t, "apply", mode)
		askPlanned(t, d, h)
		decide(t, d, true)
		page := askState(t, h, "failed")
		if page.Code != want.code || page.Said != want.said || page.Undo != (mode == "partial" || mode == "lying" || mode == "control") {
			t.Fatalf("%s: %+v", mode, page)
		}
		h.dismiss()
	}
}

func TestAskAnswersWithoutAPlan(t *testing.T) {
	d, h, fake := newAskTest(t)
	run := func(mode string) oniHelperPage {
		t.Helper()
		fake.set(t, "mode", mode)
		if _, err := oniHelperCall(t, d, "ask", `{"app":"settings"}`); err != nil {
			t.Fatal(err)
		}
		if _, err := oniHelperCall(t, d, "run", `{"prompt":"where is the bar"}`); err != nil {
			t.Fatal(err)
		}
		return askPage(oniHelperWaitFrame(t, h, mode, func(f oniHelperFrame) bool { s := askPage(f).State; return s == "done" || s == "error" }))
	}
	if page := run("old"); page.Code != "app-old" || page.Error != "Update Settings to ask it for things." {
		t.Fatalf("old: %+v", page)
	}
	if page := run("badplan"); page.State != "error" || page.Plan != nil {
		t.Fatalf("bad plan: %+v", page)
	}
	page := run("show")
	if page.State != "done" || page.Steps != 1 || page.Show == nil || page.Show.Items[0].Target != "displays/bar" {
		t.Fatalf("show: %+v", page)
	}
	if page.Show.Note != "This model can show settings, not change them." {
		t.Fatalf("the app's word about the model is lost: %+v", page.Show)
	}
	if _, err := oniHelperCall(t, d, "openShown", `{"target":"--help"}`); err == nil {
		t.Fatal("opened a target that is not on screen")
	}
	if _, err := oniHelperCall(t, d, "openShown", `{"target":"displays/bar"}`); err != nil {
		t.Fatal(err)
	}
	if calls := fake.read("app-calls"); calls != "open displays/bar\n" {
		t.Fatalf("calls: %q", calls)
	}
}

func TestAskByKey(t *testing.T) {
	d, h, fake := newAskTest(t)
	open := func() oniHelperFrame {
		t.Helper()
		h.dismiss()
		if _, err := oniHelperCall(t, d, "toggle", `{}`); err != nil {
			t.Fatal(err)
		}
		return oniHelperTopicFrame(t, h)
	}
	// the app says it is not open: the usual question box
	if f := open(); f.Surface != "composer" || f.Ask != nil {
		t.Fatalf("context failed: %+v", f)
	}
	fake.set(t, "context", `{"where":"Displays"}`)
	if f := open(); f.Ask == nil || f.Ask.App != "settings" || f.Ask.Where != "Displays" {
		t.Fatalf("key in the app: %+v", f.Ask)
	}
	h.readText = func(primary bool) (string, error) { return "selected words", nil }
	if f := open(); f.Ask != nil || f.Selection.Text != "selected words" {
		t.Fatalf("key with a selection: %+v", f)
	}
	h.readText = func(bool) (string, error) { return "", errors.New("nothing") }
	h.focused = func() oniHelperWindow { return oniHelperWindow{App: "org.example.Editor", Pid: 9, Output: "DP-1"} }
	if f := open(); f.Ask != nil || f.Surface != "composer" {
		t.Fatalf("key in another app: %+v", f)
	}
}

func TestAskCommandExitCodes(t *testing.T) {
	d, h, _ := newAskTest(t)
	testSocket(t, d)
	if err := run([]string{"ask", "settings"}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"ask", "nothing"}); err == nil || !strings.Contains(err.Error(), "cannot ask") {
		t.Fatalf("unknown app: %v", err)
	}
	if err := run([]string{"decide", "p_1", "yes"}); err == nil || err.Error() != errOniPlanGone.Error() {
		t.Fatalf("decide without a plan: %v", err)
	}
	if err := run([]string{"decide", "p_1", "maybe"}); err == nil {
		t.Fatal("maybe was taken")
	}
	// without Ryoni the box opens and says so
	path := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	h.mu.Lock()
	h.apps = nil
	h.mu.Unlock()
	if err := run([]string{"ask", "files"}); err != nil {
		t.Fatal(err)
	}
	if f := oniHelperTopicFrame(t, h); f.Ask == nil || f.Ask.Code != "no-ryoni" || f.Ask.Why != "Install Ryoni to use this." {
		t.Fatalf("without Ryoni: %+v", f.Ask)
	}
	t.Setenv("PATH", path)
	h.configure(false, nil)
	var code exitCode
	if err := run([]string{"ask", "settings"}); !errors.As(err, &code) || code != 3 {
		t.Fatalf("switched off: %v", err)
	}
}

func TestAskKeepsTheReceiptOfALongAnswer(t *testing.T) {
	d, h, fake := newAskTest(t)
	fake.set(t, "apply", "long")
	askPlanned(t, d, h)
	decide(t, d, true)
	page := askState(t, h, "done")
	if page.Said != strings.Repeat("x", 300) || !page.Undo {
		t.Fatalf("long said: %d %v", len(page.Said), page.Undo)
	}
	h.dismiss()

	// a put back the app cannot do says why, not that the plan was old
	fake.set(t, "apply", "forgot")
	askPlanned(t, d, h)
	decide(t, d, true)
	askState(t, h, "done")
	if _, err := oniHelperCall(t, d, "undoPlan", `{"plan":"p_1"}`); err != nil {
		t.Fatal(err)
	}
	if page := askState(t, h, "failed"); page.Said != "This cannot be put back any more." {
		t.Fatalf("put back: %+v", page)
	}
}

// The plan can be on screen, and answered, before the model's run has ended.
func TestAskDecisionBeforeTheRunEndsIsRemembered(t *testing.T) {
	d, h, fake := newAskTest(t)
	if _, err := oniHelperCall(t, d, "ask", `{"app":"settings"}`); err != nil {
		t.Fatal(err)
	}
	fake.set(t, "mode", "planwait")
	if _, err := oniHelperCall(t, d, "run", `{"prompt":"hide the bar"}`); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "plan", func(f oniHelperFrame) bool { return askPage(f).Plan != nil })
	decide(t, d, true)
	oniHelperWaitFrame(t, h, "done while writing", func(f oniHelperFrame) bool { p := askPage(f); return p.State == "writing" && p.Plan.State == "done" })
	fake.set(t, "go", "")
	oniHelperWaitFrame(t, h, "run over", func(f oniHelperFrame) bool { return askPage(f).State == "done" })
	fake.set(t, "mode", "words")
	if _, err := oniHelperCall(t, d, "followup", `{"prompt":"thanks"}`); err != nil {
		t.Fatal(err)
	}
	fake.waitFor(t, "in-1", "The person said yes. Bar hidden")
}

func TestAskByKeyLeavesAnAppWithoutContextAlone(t *testing.T) {
	_, h, fake := newAskTest(t)
	fake.set(t, "context", `{"where":"Downloads"}`)
	win := oniHelperWindow{App: "ryofiles", Pid: 7}
	if _, err := h.lookupApp(func(a gate.App) bool { return a.ID == "files" }, true); err != nil {
		t.Fatal(err)
	}
	if h.askFocused(h.epoch, win) || fake.read("app-calls") != "" {
		t.Fatalf("the key ran it: %q", fake.read("app-calls"))
	}
	fake.set(t, "context", "")
	if h.askFocused(h.epoch, oniHelperWindow{App: "ryoku-hub", Pid: 7}) {
		t.Fatal("an empty context opened the app's box")
	}
}

// Put back stays reachable when the person asks on, or closes the window.
func TestAskPutBackOutlivesTheWindow(t *testing.T) {
	d, h, fake := newAskTest(t)
	offered := func(what string) {
		t.Helper()
		f := oniHelperWaitFrame(t, h, what, func(f oniHelperFrame) bool { return f.PutBack })
		if f.Notice != "Bar hidden" || !f.Undo {
			t.Fatalf("%s: %+v", what, f)
		}
		fake.set(t, "app-calls", "")
		if _, err := oniHelperCall(t, d, "undo", `{}`); err != nil {
			t.Fatal(err)
		}
		fake.waitFor(t, "app-calls", "undo r_1")
		oniHelperWaitFrame(t, h, "put back", func(f oniHelperFrame) bool { return f.Notice == "Put back" && !f.Undo })
	}
	askPlanned(t, d, h)
	decide(t, d, true)
	askState(t, h, "done")
	h.dismiss()
	offered("closed")

	askPlanned(t, d, h)
	decide(t, d, true)
	askState(t, h, "done")
	fake.set(t, "mode", "words")
	if _, err := oniHelperCall(t, d, "followup", `{"prompt":"and the dock?"}`); err != nil {
		t.Fatal(err)
	}
	offered("asked on")
	// the thread goes on, so its model has to know
	oniHelperWaitFrame(t, h, "answered", func(f oniHelperFrame) bool { return askPage(f).State == "done" })
	if _, err := oniHelperCall(t, d, "followup", `{"prompt":"what is it now?"}`); err != nil {
		t.Fatal(err)
	}
	fake.waitFor(t, "in-3", "The person had it put back")

	// asked on while the first job still works
	h.dismiss()
	fake.set(t, "mode", "plan")
	fake.set(t, "apply", "wait")
	os.Remove(filepath.Join(fake.dir, "go"))
	os.Remove(filepath.Join(fake.dir, "applying"))
	askPlanned(t, d, h)
	decide(t, d, true)
	fake.waitFor(t, "applying", "")
	fake.set(t, "mode", "words")
	if _, err := oniHelperCall(t, d, "followup", `{"prompt":"and the dock?"}`); err != nil {
		t.Fatal(err)
	}
	fake.set(t, "go", "")
	offered("still working")
}

func TestAskPutBackThatFailsIsOfferedAgain(t *testing.T) {
	d, h, fake := newAskTest(t)
	askPlanned(t, d, h)
	decide(t, d, true)
	askState(t, h, "done")
	h.dismiss()
	oniHelperWaitFrame(t, h, "offered", func(f oniHelperFrame) bool { return f.PutBack })
	fake.set(t, "apply", "stuck")
	if _, err := oniHelperCall(t, d, "undo", `{}`); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "offered again", func(f oniHelperFrame) bool {
		return f.PutBack && f.Undo && f.Notice == "Settings did not open."
	})
	fake.set(t, "apply", "")
	if _, err := oniHelperCall(t, d, "undo", `{}`); err != nil {
		t.Fatal(err)
	}
	oniHelperWaitFrame(t, h, "put back", func(f oniHelperFrame) bool { return f.Notice == "Put back" && !f.Undo })
}

// The person reads the app's own words; the model never gets the account's name.
func TestAskNamesNoAccountToTheModel(t *testing.T) {
	for mode, want := range map[string]string{"named": "Moved to ~/Pictures and /run/media/…/STICK", "denied": "only in part"} {
		t.Run(mode, func(t *testing.T) {
			d, h, fake := newAskTest(t)
			home := filepath.Join(t.TempDir(), "marta")
			t.Setenv("HOME", home)
			fake.set(t, "apply", mode)
			askPlanned(t, d, h)
			decide(t, d, true)
			state := map[string]string{"named": "done", "denied": "failed"}[mode]
			if said := askState(t, h, state).Said; !strings.Contains(said, home) {
				t.Fatalf("the person should read the app's words: %q", said)
			}
			fake.set(t, "mode", "words")
			if _, err := oniHelperCall(t, d, "followup", `{"prompt":"and the dock?"}`); err != nil {
				t.Fatal(err)
			}
			fake.waitFor(t, "in-1", "and the dock?")
			sent := fake.read("in-1")
			if !strings.Contains(sent, want) || strings.Contains(sent, "marta") {
				t.Fatalf("sent to the model: %s", sent)
			}
		})
	}
}

func TestAskSeesAJobPutBackInTheApp(t *testing.T) {
	d, h, fake := newAskTest(t)
	look := func() {
		t.Helper()
		if _, err := oniHelperCall(t, d, "lookPlan", `{"plan":"p_1"}`); err != nil {
			t.Fatal(err)
		}
		h.bg.Wait()
	}
	askPlanned(t, d, h)
	look() // nothing was done yet, so there is nothing to ask the app
	decide(t, d, true)
	askState(t, h, "done")
	if strings.Contains(fake.read("app-calls"), "show") {
		t.Fatal("asked about a plan that was not done")
	}
	// an app without the verb keeps its Put back
	look()
	if page := askState(t, h, "done"); !page.Undo || page.Said != "Bar hidden" {
		t.Fatalf("after an app that cannot say: %+v", page)
	}
	fake.set(t, "back", "r_2")
	look()
	if page := askState(t, h, "done"); !page.Undo {
		t.Fatalf("another job's answer took Put back away: %+v", page)
	}
	fake.set(t, "back", "r_1")
	look()
	if page := askState(t, h, "undone"); page.Undo || page.Said != "Put back in Settings." || strings.Contains(fake.read("app-calls"), "undo") {
		t.Fatalf("put back in the app: %+v", page)
	}
}

func TestAskPutBackTwiceIsNoFailure(t *testing.T) {
	d, h, fake := newAskTest(t)
	fake.set(t, "apply", "forgot")
	askPlanned(t, d, h)
	decide(t, d, true)
	askState(t, h, "done")
	fake.set(t, "back", "r_1")
	if _, err := oniHelperCall(t, d, "undoPlan", `{"plan":"p_1"}`); err != nil {
		t.Fatal(err)
	}
	if page := askState(t, h, "undone"); page.Undo || page.Said != "Put back in Settings." || page.Code != "" {
		t.Fatalf("put back twice: %+v", page)
	}
}
