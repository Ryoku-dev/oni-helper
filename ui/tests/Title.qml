//@ pragma Env QML_XHR_ALLOW_FILE_READ=1
import QtQuick
import Quickshell
import Lithic

// A multi-line question shows its first line as the window's title, not its lines run together.
ShellRoot {
    id: test
    OniHelper { id: oni }
    property int seq: 1
    function show(text) {
        oni.take({ on: true, seq: test.seq++, surface: "window", keyboard: true,
            anchor: { kind: "pointer", x: 550, y: 300 },
            selection: { mode: "read", text: "Simple sentence." },
            status: { ready: true, model: "Example" }, actions: [],
            pages: [{ turn: 0, action: "ask", prompt: "p1 one\n\np2 two", title: "p1 one\n\np2 two", state: "done", text }] });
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
    Component.onCompleted: test.show("Short answer.")
    Timer {
        id: tick
        property int step: 0
        interval: 90
        repeat: true
        running: true
        onTriggered: {
            const win = oni.overlay;
            if (!win || !win.sized || win.view !== "window" || win.stageT !== 1) return;
            test.check(test.find(win.contentItem, i => i.text === "p1 one"), "the title is not the first line");
            console.log("Oni title passed");
            Qt.exit(0);
        }
    }
}
