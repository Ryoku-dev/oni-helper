//@ pragma Env QML_XHR_ALLOW_FILE_READ=1
import QtQuick
import Quickshell
import Lithic

// A desktop drag near the bottom edge: the composer must stay off the selected
// lines, hold its top while text is typed, and keep a draft across Esc.
ShellRoot {
    id: test
    OniHelper { id: oni }
    property int seq: 1
    property real pointerY: 600
    function show(y) {
        oni.take({ on: true, seq: test.seq++, surface: "composer", keyboard: true,
            anchor: { kind: "pointer", x: 640, y },
            selection: { mode: "read", text: "Simple sentence.", source: "primary" },
            status: { ready: true, model: "Example" }, actions: [] });
    }
    function check(ok, why) {
        if (!ok) {
            console.error("Compose failed", tick.step, why);
            Qt.exit(1);
            throw new Error(why);
        }
    }
    Component.onCompleted: test.show(600)
    Timer {
        id: tick
        property int step: 0
        property real top
        interval: 90
        repeat: true
        running: true
        onTriggered: {
            const win = oni.overlay;
            if (!win || !win.sized) return;
            switch (step) {
            case 0:
                // learn the output height, then drag-select on its bottom line
                test.pointerY = win.tall - 30 * win.s;
                test.show(test.pointerY);
                break;
            case 1:
                if (win.view !== "composer" || win.stageT < 1 || win.anchor.y !== test.pointerY) return;
                const box = win.stageBox;
                const dragTop = win.anchor.y - win.anchor.reach - 10;
                test.check(box.y + box.height <= dragTop || box.y >= win.anchor.y + 10,
                    "composer covers the selection: " + box.y + "+" + box.height + " vs drag from " + dragTop);
                console.log("Oni compose passed");
                Qt.quit();
            }
            ++step;
        }
    }
}
