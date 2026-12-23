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
    function show(pages) {
        oni.take({ on: true, seq: test.seq++, surface: "window", keyboard: true,
            selection: {}, status: { ready: true }, anchor: { kind: "pointer", x: 310, y: 120 },
            pages, page: pages.length - 1 });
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
                test.show([test.page(0, "Hi?", "done", test.long)]);
                break;
            case 1:
                if (tick.wait(900)) return;
                test.check(answer.height > 300 * win.s && answer.height <= 0.7 * win.tall + 1, "a long answer is not fitted: " + answer.height);
                test.show([test.page(0, "Hi?", "done", test.long), test.page(1, "Make it shorter", "done", "Shorter.")]);
                tick.since = Date.now();
                break;
            case 2:
                if (tick.wait(900)) return;
                test.check(win.answerScroll.top >= -1 && win.answerScroll.top < 24 * win.s, "the follow-up's top is not in view: " + win.answerScroll.top);
                test.show([test.page(0, "Hi?", "done", test.long), test.page(1, "Make it shorter", "error", "", "The model answered 503")]);
                tick.since = Date.now();
                break;
            case 3:
                if (tick.wait(900)) return;
                const r = answer.regenRect();
                test.check(r.y >= 0 && r.y + r.height <= answer.height, "Retry is out of view: " + r.y + " of " + answer.height);
                console.log("Oni fit passed", Lithic.design);
                Qt.quit();
                break;
            }
            ++step;
            tick.since = Date.now();
        }
    }
}
