//@ pragma Env QML_XHR_ALLOW_FILE_READ=1
import QtQuick
import Quickshell
import Lithic

// A multi-line question shows its first line as the window's title, not its lines run together.
// Then the service refuses: an edited question and one about a picture keep their words, and
// one closed before the refusal comes stays closed.
// First of all, a follow-up sent while an answer writes waits for the end of it.
ShellRoot {
    id: test
    OniHelper {
        id: oni
        function call(method, args, cb) {
            if (method === "followup") test.asked.push(args.prompt);
            const refuse = () => { if (cb) cb(false, null, "The model is now Example. Ask again to use it."); };
            if (test.late) test.refuse = refuse; else refuse();
        }
    }
    property bool late: false
    property var asked: []
    function answer(state) {
        oni.take({ on: true, seq: 1, surface: "window", keyboard: true, anchor: { kind: "pointer", x: 550, y: 300 },
            selection: { mode: "read", text: "Simple sentence." }, status: { ready: true, model: "Example" }, actions: [],
            pages: [{ turn: 0, action: "ask", prompt: "One", title: "One", state, text: "Some words.", error: state === "error" ? "Boom" : "" }] });
    }
    // what ends the answer, and whether the waiting question then goes
    readonly property var ends: [["error", ""], ["edited", ""], ["stopped", ""], ["done", "Two"]]
    property var refuse: null
    property int seq: 2
    function compose(selection) {
        oni.take({ on: true, seq: test.seq++, surface: "composer", keyboard: true, anchor: { kind: "pointer", x: 550, y: 300 },
            selection, status: { ready: true, model: "Example" }, actions: [], pages: [] });
    }
    function show(text) {
        oni.take({ on: true, seq: test.seq++, surface: "window", keyboard: true,
            anchor: { kind: "pointer", x: 550, y: 300 },
            selection: { mode: "read", text: "Simple sentence." },
            status: { ready: true, model: "Example" }, actions: [],
            pages: [{ turn: 0, action: "ask", prompt: "p1 one\n\np2 two", title: "p1 one\n\np2 two", state: "done", text }] });
    }
    function showFailed() {
        oni.take({ on: true, seq: test.seq++, surface: "window", keyboard: true,
            anchor: { kind: "pointer", x: 550, y: 300 },
            selection: { mode: "read", text: "Simple sentence." },
            status: { ready: true, model: "Example" }, actions: [],
            pages: [{ turn: 0, action: "ask", prompt: "Why did this fail", title: "Why did this fail", state: "error", error: "Boom" }] });
    }
    function check(ok, why) {
        if (!ok) {
            console.error("Title failed", tick.step, why);
            Qt.exit(1);
            throw new Error(why);
        }
    }
    function find(item, test_) {
        if (test_(item)) return item;
        for (const child of item.children) {
            const hit = test.find(child, test_);
            if (hit) return hit;
        }
        return null;
    }
    Component.onCompleted: test.answer("writing")
    Timer {
        id: tick
        property int step: 0
        property int wait: 0
        property int end: 0
        property bool ended: false
        interval: 90
        repeat: true
        running: true
        onTriggered: {
            const win = oni.overlay;
            if (step === 5) {
                // the box is closed, and the next is opened without the picture
                if (win && win.view !== "") return;
                test.compose({ mode: "read", text: "" });
                step = 6;
                return;
            }
            if (step === 8) {
                if (win && win.view !== "") return;
                test.refuse();
                test.check(!oni.overlay || oni.overlay.view === "", "a closed bubble opened again");
                console.log("Oni title passed");
                Qt.exit(0);
                return;
            }
            if (!win || !win.sized || win.stageT !== 1) return;
            const box = step > 2 && test.find(win.contentItem, i => i.sendsLine !== undefined);
            if (step === 3) {
                if (win.view !== "composer" || !box) return;
                win.sendQuestion("What is in it?");
                step = 4;
                return;
            }
            if (step === 4) {
                if (win.view !== "composer" || !box) return;
                test.check(box.text === "What is in it?", "a refused question about a picture is lost: " + box.text);
                oni.take({ on: true, seq: test.seq++, surface: "none" });
                step = 5;
                return;
            }
            if (step === 6) {
                if (win.view !== "composer" || !box) return;
                test.check(box.text === "", "the next box has the words of another: " + box.text);
                // the note of one refusal still shows when the next comes, to a bubble closed meanwhile
                win.sendQuestion("First");
                step = 7;
                return;
            }
            if (step === 7) {
                if (win.view !== "composer" || !box) return;
                test.late = true;
                win.sendQuestion("Second");
                test.late = false;
                win.closeAll();
                step = 8;
                return;
            }
            if (win.view !== "window") return;
            if (end < test.ends.length) {
                const box = test.find(win.contentItem, i => i.cueGap !== undefined);
                const [how, goes] = test.ends[end];
                if (!ended) {
                    if (!box.writing) return;
                    box.follow.text = "Two";
                    box.follow.submit();
                    test.check(test.asked.length === 0 && box.follow.text === "Two", "a follow-up did not wait for the answer");
                    if (how === "edited") box.follow.text = "Two and";
                    if (how === "stopped") box.stop();
                    test.answer(how === "error" ? "error" : "done");
                    ended = true;
                    return;
                }
                test.check(test.asked.join() === goes, how + ": asked " + test.asked.join());
                test.check(box.follow.text !== "", how + ": the typed words are lost");
                ended = false;
                if (++end < test.ends.length) test.answer("writing"); else { box.follow.text = ""; test.show("Short answer."); }
                return;
            }
            if (step === 0) {
                test.check(test.find(win.contentItem, i => i.text === "p1 one"), "the title is not the first line");
                test.showFailed();
                step = 1;
                return;
            }
            // the failed single turn names its question, and the scroll cue keeps off Retry
            if (!test.find(win.contentItem, i => i.text === "Boom") && ++wait < 40) return;
            const ask = test.find(win.contentItem, i => i.Accessible.name === "You asked: Why did this fail" && i.visible);
            test.check(ask, "the failed question is not shown");
            const answer = test.find(win.contentItem, i => i.cueGap !== undefined);
            test.check(answer && answer.cueGap >= 8 * win.s, "the scroll cue sits on the error card: " + (answer && answer.cueGap));
            answer.startEdit("Why did it fail?");
            answer.follow.send(answer.follow.text);
            test.check(answer.editing && answer.follow.text === "Why did it fail?", "a refused edit is lost: " + answer.follow.text);
            test.compose({ mode: "read", text: "", hasImage: true });
            step = 3;
            wait = 0;
        }
    }
}
