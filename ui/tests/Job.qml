//@ pragma Env QML_XHR_ALLOW_FILE_READ=1
import QtQuick
import Quickshell
import Lithic
import Ryoku.Ui.Singletons

// Asking an app, from the box to put back, on frames as the service sends
// them: what the window shows, what each press calls, and that no early or
// held key says yes.
ShellRoot {
    id: test
    OniHelper {
        id: oni
        function call(method, args, cb) {
            test.calls.push(method + " " + JSON.stringify(args || {}));
            if (cb) cb(true, { page: method === "followup" ? 1 : 0 }, "");
        }
    }
    property var calls: []
    property var pages: []
    property int seq: 1
    readonly property var ask: ({ app: "files", name: "Ryofiles", oni: "cat", where: "Downloads", about: "3 files selected", question: "" })
    readonly property var plan: ({ id: "p_1", title: "Rename 12 files by date", yes: "Rename", total: 12, note: "2 files stay as they are.", drawn: false,
        rows: Array.from({ length: 8 }, (_, i) => ({ label: "IMG_204" + i + "_from_the_long_holiday_by_the_sea.jpg", from: "", to: "2026-08-0" + (i + 1) + " 14.12.jpg" })) })

    function frame(extra) {
        oni.take(Object.assign({ on: true, seq: test.seq, keyboard: true, anchor: { kind: "pointer", x: 640, y: 160 },
            selection: { mode: "read", app: "ryofiles" }, ask: test.ask, actions: [],
            status: { ready: true, model: "Ember", usedPercent: 38 }, page: Math.max(0, test.pages.length - 1), pages: test.pages }, extra));
    }
    function box(more) { test.seq++; test.pages = []; test.frame(Object.assign({ surface: "composer" }, more)); }
    // the daemon's newest page, replaced
    function page(more) {
        test.pages = [Object.assign({ turn: 0, action: "ask", prompt: "Rename these by date", title: "Rename these by date", state: "done", text: "" }, more)];
        test.frame({ surface: "window" });
    }
    function planned(state, more, plan) {
        test.page(Object.assign({ plan: Object.assign({ state }, plan || test.plan) }, more));
    }
    function check(ok, why) {
        if (!ok) {
            console.error("Job failed at step", tick.step, why, JSON.stringify(test.calls.slice(-4)));
            Qt.exit(1);
            throw new Error(why);
        }
    }
    function called(line) {
        test.check(test.calls[test.calls.length - 1] === line, "last call is " + test.calls[test.calls.length - 1] + ", not " + line);
    }
    function find(item, has) {
        if (item[has] !== undefined) return item;
        for (const child of item.children) {
            const hit = test.find(child, has);
            if (hit) return hit;
        }
        return null;
    }
    function seen(item, text) {
        if (!item.visible) return false;
        if (String(item.text || "") === text) return true;
        return Array.from(item.children).some(child => test.seen(child, text));
    }
    function press(key, more) { return job.key(Object.assign({ key, modifiers: 0, text: "", isAutoRepeat: false }, more)); }

    property var win: oni.overlay
    property var job: null
    property var composer: null
    Component.onCompleted: test.box()
    Timer {
        id: tick
        property int step: 0
        property int asked: 0
        interval: 120
        repeat: true
        running: true
        onTriggered: {
            const win = oni.overlay;
            if (step === 25 && !win) {
                // the window went for Ryoku Apps: ask again, without Ryoni
                test.box({ ask: Object.assign({}, test.ask, { why: "Install Ryoni to use this.", code: "no-ryoni" }) });
                ++step;
                return;
            }
            if (!win || !win.sized) return;
            test.job = win.view === "window" ? test.find(win.contentItem, "answered") : null;
            const job = test.job;
            const root = win.contentItem;
            switch (step) {
            case 0:
                if (win.view !== "composer" || win.stageT < 1) return;
                test.composer = test.find(root, "hasText");
                test.check(test.seen(root, "Ask Ryofiles"), "the box does not say what is asked");
                test.check(test.seen(root, "Downloads, 3 files selected"), "the box does not say where");
                test.check(test.seen(root, "Ember, 62% left this month"), "no allowance line");
                test.check(!test.seen(root, "Quick actions") && !test.seen(root, "Screen") && !test.seen(root, "Clipboard"), "selection chips in an app's box");
                test.composer.text = "Rename these by date";
                test.composer.submit();
                test.called('run {"prompt":"Rename these by date"}');
                test.page({ state: "writing", modelName: "Ryoku Ember", providerName: "your plan" });
                break;
            case 1:
                if (!job || win.stageT < 1) return;
                test.check(job.stage === "looking" && test.seen(root, "Looking") && test.seen(root, "Stop"), "not looking: " + job.stage);
                test.check(win.stays && !win.catching, "a click elsewhere would end the job");
                test.check(job.cursor === "", "Stop is marked before the keyboard was used");
                test.press(Qt.Key_Return);
                test.planned("waiting");
                // the Enter that sent the question, again, at once
                test.press(Qt.Key_Return);
                test.press(Qt.Key_Space);
                // and a press that was meant for Stop
                job.press(true);
                test.check(job.stage === "plan" && job.cursor === "", "a new plan has a mark");
                test.called('run {"prompt":"Rename these by date"}');
                break;
            case 2: case 3: case 4: case 5:
                break;
            case 6:
                test.press(Qt.Key_Return);
                test.press(Qt.Key_Down);
                test.press(Qt.Key_Return);
                test.called('run {"prompt":"Rename these by date"}');
                test.check(test.seen(root, "and 4 more") && test.seen(root, "2 files stay as they are.") && test.seen(root, "Rename") && test.seen(root, "No"), "plan incomplete");
                test.check(job.rows.view.interactive && job.rows.view.height < job.rows.view.contentHeight, "more than six rows do not scroll");
                test.check(win.stageBox.y >= 0 && win.stageBox.y + win.stageBox.height <= win.tall, "the plan leaves the screen");
                win.outsidePress();
                test.check(win.view === "window" && !win.closing && !win.catching, "a plan went away on a click elsewhere");
                test.press(Qt.Key_Return, { isAutoRepeat: true });
                test.called('run {"prompt":"Rename these by date"}');
                test.press(Qt.Key_Left);
                test.check(job.cursor === "no", "a first Left does not mark No");
                test.press(Qt.Key_Right);
                test.check(job.cursor === "yes", "Right does not move to Yes");
                // the person went to the app and came back: Enter is harmless again
                win.keysLent = true;
                win.keysLent = false;
                test.check(job.cursor === "", "the mark stayed after leaving");
                test.press(Qt.Key_Return);
                test.called('run {"prompt":"Rename these by date"}');
                test.press(Qt.Key_Right);
                test.check(job.cursor === "yes", "a first Right does not mark Yes");
                test.press(Qt.Key_Right);
                test.check(job.cursor === "no", "Right does not go round to No");
                test.press(Qt.Key_Left);
                test.check(job.cursor === "yes", "Left does not move back");
                test.press(Qt.Key_Tab);
                test.check(job.cursor === "no", "Tab does not move");
                win.keysLent = true;
                win.keysLent = false;
                test.press(Qt.Key_Tab);
                test.check(job.cursor === "yes", "a first Tab does not mark Yes");
                test.press(Qt.Key_Tab);
                test.press(Qt.Key_Backtab);
                test.press(Qt.Key_Return);
                test.called('decide {"plan":"p_1","yes":true}');
                test.press(Qt.Key_Return);
                test.check(test.calls.filter(c => c.startsWith("decide")).length === 1, "yes twice");
                test.planned("working", { progress: { done: 3, total: 12, text: "IMG_2044.jpg" }, modelName: "Ryoku Ember", providerName: "your plan" });
                break;
            case 7:
                test.check(job.stage === "working" && test.seen(root, "Working, 3 of 12") && test.seen(root, "IMG_2044.jpg") && !test.seen(root, "No"), "no progress");
                test.press(Qt.Key_Return);
                test.called('decide {"plan":"p_1","yes":true}');
                test.press(Qt.Key_Tab);
                test.press(Qt.Key_Return);
                test.called("cancel {}");
                test.check(!test.seen(root, "<b>Ryoku Ember</b> · your plan"), "a job still at work is signed");
                test.planned("done", { said: "12 files renamed", undo: true, model: "Auto", modelName: "Ryoku Ember", providerName: "your plan" });
                break;
            case 8:
                test.check(test.seen(root, "<b>Ryoku Ember</b> · your plan"), "the answer does not say who gave it");
                test.check(job.stage === "done" && test.seen(root, "12 files renamed") && test.seen(root, "Put back"), "no result");
                test.check(job.cursor === "@follow" && job.follow.input.activeFocus, "the next question has no field");
                const before = test.calls.length;
                test.press(Qt.Key_Return);
                test.check(test.calls.length === before, "Enter after the yes did something");
                test.press(Qt.Key_Tab);
                test.press(Qt.Key_Tab);
                while (job.cursor !== "undo") test.press(Qt.Key_Tab);
                test.press(Qt.Key_Return);
                test.called('undoPlan {"plan":"p_1"}');
                test.planned("undone", { said: "Put back" });
                break;
            case 9:
                test.check(job.stage === "undone" && !job.canUndo, "still offers put back");
                test.check(!job.rows.visible && !test.seen(root, test.plan.title) && test.seen(root, "Put back"), "the old list is still up after put back");
                test.check(test.seen(root, "Ask for something else"), "the field does not ask for something else");
                job.follow.text = "Now by size";
                job.follow.submit();
                test.called('followup {"prompt":"Now by size"}');
                test.check(job.stage === "looking", "a follow-up does not look");
                test.press(Qt.Key_Escape);
                test.called("dismiss {}");
                test.box();
                break;
            case 10:
                if (win.view !== "composer" || win.stageT < 1) return;
                test.composer = test.find(root, "hasText");
                test.composer.text = "Hide the bar";
                test.composer.submit();
                test.planned("waiting");
                break;
            case 11: case 12: case 13: case 14: case 15:
                break;
            case 16:
                if (!job) return;
                test.press(Qt.Key_Escape);
                test.called('decide {"plan":"p_1","yes":false}');
                test.box();
                break;
            case 17:
                if (win.view !== "composer" || win.stageT < 1) return;
                test.composer = test.find(root, "hasText");
                test.composer.text = "Rename these by date";
                test.composer.submit();
                test.planned("waiting", {}, Object.assign({}, test.plan, { drawn: true, id: "p_2" }));
                break;
            case 18: case 19:
                break;
            case 20:
                if (!job || win.stageT < 1) return;
                test.check(!job.rows.visible && !test.seen(root, "and 4 more") && test.seen(root, "2 files stay as they are."), "rows beside a drawn preview");
                test.check(Math.round(win.stageBox.width) === Math.round(380 * win.s) && win.stageBox.height < 260 * win.s, "a drawn plan is not small: " + win.stageBox);
                test.page({ state: "done", text: "Here it is.", show: { title: "1 file", items: [{ label: "Tax 2025.pdf", detail: "Documents", target: "t-1" }], note: "It only shows." } });
                break;
            case 21:
                test.check(test.seen(root, "It only shows."), "the app's word about the model is missing");
                job.noted = true;
                test.check(!test.seen(root, "It only shows."), "the app's word stands twice in one bubble");
                test.check(job.stage === "answer" && test.seen(root, "Tax 2025.pdf") && test.seen(root, "1 file"), "no list");
                test.press(Qt.Key_Down);
                test.press(Qt.Key_Tab);
                while (job.cursor !== "show:0") test.press(Qt.Key_Tab);
                test.press(Qt.Key_Return);
                test.called('openShown {"target":"t-1"}');
                test.check(!win.stays && win.catching, "a finished answer does not close on a click elsewhere");
                test.page({ state: "done", text: "" });
                break;
            case 22:
                test.check(test.seen(root, "No answer came back. Try other words, or another model."), "nothing said for no answer");
                test.page({ state: "error", error: "Update Ryofiles to ask it for things.", code: "app-old" });
                break;
            case 23:
                test.check(test.seen(root, "Update Ryofiles to ask it for things.") && test.seen(root, "Retry") && test.seen(root, "Choose another model"), "error without its ways on");
                job.activate("retry");
                test.called("regenerate {}");
                // each refusal of Ember leads with what helps, and Enter is on it
                for (const [code, first] of [["ember-signin", "signin"], ["free_asks_used", "model"], ["entitlement", "model"], ["offline", "retry"]]) {
                    test.page({ state: "error", error: "Refused.", code: code });
                    test.check(job.cursor === first && test.seen(root, "Retry") === (first !== "model"), code + " leads with " + job.cursor);
                    test.check(test.seen(root, "Refused.") === (code === "offline"), code + " is not said in the window's own words");
                }
                test.page({ state: "error", error: "Update Ryofiles to ask it for things.", code: "app-old" });
                break;
            case 24:
                job.activate("apps");
                break;
            case 25:
                return;
            case 26:
                if (win.view !== "composer" || win.stageT < 1) return;
                test.check(test.seen(root, "Install Ryoni to use this.") && test.seen(root, "Open Ryoku Apps") && !test.seen(root, "Choose another model"), "why is not said");
                test.box({ ask: Object.assign({}, test.ask, { question: "Where is the tax file?" }), status: { ready: true, model: "Local" } });
                break;
            case 27:
                if (win.view !== "composer" || win.stageT < 1) return;
                test.composer = test.find(root, "hasText");
                test.check(test.composer.text === "Where is the tax file?", "the app's question is not in the field");
                test.check(!test.seen(root, "Ember, 62% left this month"), "an allowance for another model");
                test.check(!test.calls.slice(-1)[0].startsWith("run"), "the app's question was sent by itself");
                // at 200% the rows give way, so the warning and the yes stay in view
                Tokens.uiScales = { winit: 2 };
                test.box();
                break;
            case 28:
                if (win.view !== "composer" || win.stageT < 1) return;
                test.composer = test.find(root, "hasText");
                test.composer.text = "Rename these by date";
                test.composer.submit();
                test.planned("waiting", { text: "These have a date inside, so I named them by it." });
                break;
            case 29: case 30: case 31:
                break;
            case 32:
                if (!job || win.stageT < 1) return;
                const bottom = item => item.mapToItem(job, 0, item.height).y;
                test.check(job.height <= win.tall && win.stageBox.y + win.stageBox.height <= win.tall, "taller than the screen");
                test.check(bottom(job.rows) <= job.height - 100, "the rows run under the buttons: " + bottom(job.rows) + " of " + job.height);
                test.check(job.rows.view.height >= Math.min(job.rows.view.contentHeight, 90 * win.s), "too few rows in view: " + job.rows.view.height + " of " + job.rows.view.contentHeight);
                test.check(test.seen(root, "2 files stay as they are."), "no warning");
                test.planned("undone", { said: "Put back" });
                break;
            case 33: case 34:
                break;
            case 35:
                test.check(test.seen(root, "Put back") && job.wanted <= job.height, "the result is out of view: " + job.wanted + " in " + job.height);
                test.planned("done", { said: "12 files renamed", undo: true });
                break;
            case 36: case 37:
                break;
            case 38:
                test.check(job.wanted <= job.height, "the result and put back do not fit: " + job.wanted + " in " + job.height);
                win.lookJob();
                test.called('lookPlan {"plan":"p_1"}');
                // off the pointer, which rests in the middle of this screen
                Tokens.uiScales = {};
                win.winX = 0;
                win.winY = 0;
                test.check(!win.keysLent, "a listed plan gave the keyboard away as it ended");
                test.planned("working", {}, Object.assign({}, test.plan, { drawn: true }));
                break;
            case 39: case 40:
                break;
            case 41:
                win.keysLent = false;
                test.planned("done", { said: "12 files renamed" }, Object.assign({}, test.plan, { drawn: true }));
                break;
            case 42:
                test.check(!win.keysLent && win.leaving, "whoever types on after the yes is no longer in the bubble");
                win.leftAt = null;           // the test's own pointer rests somewhere too
                win.pointerAt(900, 600);
                test.check(!win.keysLent, "a pointer that rests took the keyboard");
                win.pointerAt(904, 600);
                test.check(win.keysLent && !win.leaving && !win.catching, "a pointer on its way to the app's own Undo does not bring the keyboard");
                test.planned("working", {}, Object.assign({}, test.plan, { drawn: true }));
                break;
            case 43: case 44:
                break;
            case 45:
                win.lend();
                test.planned("done", { said: "12 files renamed" }, Object.assign({}, test.plan, { drawn: true }));
                break;
            case 46:
                test.check(win.keysLent && !win.leaving && !win.catching, "the end of a job took the keyboard from whoever works in the app");
                console.log("Oni job passed");
                Qt.quit();
            }
            ++step;
        }
    }
}
