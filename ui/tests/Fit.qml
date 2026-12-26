//@ pragma Env QML_XHR_ALLOW_FILE_READ=1
import QtQuick
import Quickshell
import Lithic

// The answer window fits its thread: a one-line answer leaves little empty,
// a follow-up that arrives whole shows its own top, and an error shows Retry.
ShellRoot {
    id: test
    OniHelper { id: oni }
    property int seq: 1
    readonly property string long: "A long paragraph of reply.\n\n".repeat(30)
    function page(turn, prompt, state, text, error) {
        return { turn, action: "ask", prompt, title: prompt, state, text: text || "", error: error || "" };
    }
    property var pair: []
    function show(pages, quoted, at) {
        oni.take({ on: true, seq: test.seq++, surface: "window", keyboard: true,
            selection: quoted ? { text: quoted } : {}, status: { ready: true }, anchor: { kind: "pointer", x: 310, y: 120 },
            pages, page: at === undefined ? pages.length - 1 : at });
    }
    function check(ok, why) {
        if (!ok) {
            console.error("Fit failed", tick.step, why);
            Qt.exit(1);
            throw new Error(why);
        }
    }
    function find(item) {
        if (item.copiedNote !== undefined) return item;
        for (const child of item.children) {
            const hit = test.find(child);
            if (hit) return hit;
        }
        return null;
    }
    Component.onCompleted: test.show([test.page(0, "Hi?", "done", "Hi")])
    Timer {
        id: tick
        property int step: 0
        property real held: 0
        property real since: Date.now()
        interval: 16
        repeat: true
        running: true
        function wait(ms) { return Date.now() - tick.since < ms; }
        onTriggered: {
            const win = oni.overlay;
            if (!win || win.stageT !== 1 || win.stageOpacity !== 1) return;
            const answer = test.find(win.contentItem);
            switch (step) {
            case 0:
                if (tick.wait(900)) return;
                test.check(win.answerScroll.empty < 16 * win.s, "a one-line answer left " + win.answerScroll.empty + " px empty");
                test.check(win.answerScroll.end < 1, "a one-line answer does not fit: " + win.answerScroll.end);
                // by hand: no jump from a short window, and 300 stays the least one may choose
                const short_ = answer.height;
                answer.resizeBy(0, 1);
                test.check(Math.abs(answer.height - short_ - 1) < 1, "one pixel of dragging jumped to " + answer.height);
                answer.resizeBy(0, -500);
                test.check(Math.abs(answer.height - short_ - 1) < 1, "dragged under the fit: " + answer.height);
                answer.resizeDone();
                test.check(oni.winHeight >= Math.round(300 * win.s), "remembered less than the least: " + oni.winHeight);
                answer.resizeBy(0, 200);
                answer.resizeBy(0, -500);
                test.check(Math.abs(answer.height - Math.round(300 * win.s)) < 1, "the least size by hand moved: " + answer.height);
                // a follow-up is written in a window with room to read it, and it holds still
                test.show([test.page(0, "Hi?", "done", "Hi")]);
                test.show([test.page(0, "Hi?", "done", "Hi"), test.page(1, "More", "writing", "One")]);
                tick.since = Date.now();
                break;
            case 1:
                if (tick.wait(600)) return;
                test.check(answer.height >= Math.round(300 * win.s), "a follow-up is written in " + answer.height);
                tick.held = answer.height;
                test.show([test.page(0, "Hi?", "done", "Hi"), test.page(1, "More", "writing", test.long)]);
                break;
            case 2:
                if (tick.wait(600)) return;
                test.check(answer.height === tick.held, "the window jumped while writing: " + answer.height);
                test.show([test.page(0, "Hi?", "done", "Hi"), test.page(1, "More", "done", "Two.")]);
                break;
            case 3:
                if (tick.wait(900)) return;
                test.check(win.answerScroll.empty < 16 * win.s && win.answerScroll.end < 1, "two short turns are not fitted: " + win.answerScroll.empty);
                test.show([test.page(0, "Hi?", "done", "Hi")], "A quoted line of the selection.\n".repeat(8));
                break;
            case 4:
                if (tick.wait(300)) return;
                tick.held = answer.height;
                answer.quoteOpen = true;
                break;
            case 5:
                if (tick.wait(600)) return;
                test.check(answer.height > tick.held && win.answerScroll.end < 1, "an opened quote hides the answer: " + tick.held + " to " + answer.height + " past " + win.answerScroll.end + " chrome " + answer.chrome);
                answer.quoteOpen = false;
                test.show([test.page(0, "Hi?", "done", test.long)]);
                break;
            case 6:
                if (tick.wait(900)) return;
                test.check(answer.height > 300 * win.s && answer.height <= 0.7 * win.tall + 1, "a long answer is not fitted: " + answer.height);
                test.show([test.page(0, "Hi?", "done", test.long), test.page(1, "Make it longer", "done", test.long)]);
                tick.since = Date.now();
                break;
            case 7:
                if (tick.wait(900)) return;
                test.check(win.answerScroll.top >= -1 && win.answerScroll.top < 24 * win.s, "the follow-up's top is not in view: " + win.answerScroll.top);
                test.show([test.page(0, "Hi?", "done", test.long), test.page(1, "Make it shorter", "error", "", "The model answered 503")]);
                tick.since = Date.now();
                break;
            case 8:
                if (tick.wait(900)) return;
                const r = answer.regenRect();
                test.check(r.y >= 0 && r.y + r.height <= answer.height, "Retry is out of view: " + r.y + " of " + answer.height);
                // a short answer and a long one to the same question, by the pager
                test.pair = [test.page(0, "Hi?", "done", test.long), test.page(0, "Hi?", "done", "Hi")];
                test.show(test.pair);
                break;
            case 9:
                if (tick.wait(900)) return;
                tick.held = answer.height;
                test.check(win.answerScroll.empty < 16 * win.s, "the short of two answers left " + win.answerScroll.empty);
                test.show(test.pair, "", 0);
                break;
            case 10:
                if (tick.wait(900)) return;
                test.check(answer.height > tick.held + 100, "paging to a long answer kept " + answer.height);
                console.log("Oni fit passed", Lithic.design);
                Qt.quit();
                break;
            }
            ++step;
            tick.since = Date.now();
        }
    }
}
