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
    property string quote: "Simple sentence."
    function show(y) {
        oni.take({ on: true, seq: test.seq++, surface: "composer", keyboard: true,
            anchor: { kind: "pointer", x: 640, y },
            selection: { mode: "read", text: test.quote, source: "primary" },
            status: { ready: true, model: "Example", usedPercent: 38 }, actions: [] });
    }
    function check(ok, why) {
        if (!ok) {
            console.error("Compose failed", tick.step, why);
            Qt.exit(1);
            throw new Error(why);
        }
    }
    function find(item) {
        if (item.hasText !== undefined) return item;
        for (const child of item.children) {
            const hit = test.find(child);
            if (hit) return hit;
        }
        return null;
    }
    function says(item, words) {
        if (!item.visible) return false;
        if (String(item.text || "").includes(words)) return true;
        for (const child of item.children)
            if (test.says(child, words)) return true;
        return false;
    }
    Component.onCompleted: test.show(600)
    Timer {
        id: tick
        property int step: 0
        property real top
        property var composer
        interval: 90
        repeat: true
        running: true
        onTriggered: {
            const win = oni.overlay;
            if (step < 6 && (!win || !win.sized)) return;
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
                // the allowance has no room beside the chips of a plain question
                test.check(!test.says(win.contentItem, "left this month"), "the allowance is drawn over the chips");
                tick.top = box.y;
                break;
            case 2:
                tick.composer = test.find(win.contentItem);
                test.check(tick.composer, "no composer");
                tick.composer.text = "one line";
                break;
            case 3:
                test.check(win.stageBox.y === tick.top, "composer top moved with one line: " + win.stageBox.y + " vs " + tick.top);
                tick.composer.text = "a\nb\nc";
                break;
            case 4:
                test.check(win.stageBox.y === tick.top, "composer top moved with three lines: " + win.stageBox.y + " vs " + tick.top);
                tick.composer.text = "1\n2\n3\n4\n5\n6\n7";
                break;
            case 5:
                test.check(tick.composer.lineCount === 7, "lines " + tick.composer.lineCount);
                test.check(tick.composer.shownLines === 5, "shows " + tick.composer.shownLines + " lines, not 5 whole ones");
                test.check(win.stageBox.y === tick.top, "composer top moved with seven lines");
                test.check(win.stageBox.y + win.stageBox.height <= win.anchor.y - win.anchor.reach - 10, "grown composer covers the selection");
                tick.composer.text = "my half written question";
                tick.composer.key({ key: Qt.Key_Escape });
                break;
            case 6:
                // the exit ends and the overlay goes; the shortcut then asks again
                if (oni.overlay) return;
                test.show(test.pointerY);
                break;
            case 7:
                if (!oni.overlay || !oni.overlay.sized || oni.overlay.view !== "composer") return;
                tick.composer = test.find(oni.overlay.contentItem);
                test.check(tick.composer.text === "my half written question", "draft lost after Esc: '" + tick.composer.text + "'");
                tick.composer.discard();
                break;
            case 8:
                if (oni.overlay) return;
                test.show(test.pointerY);
                break;
            case 9:
                if (!oni.overlay || !oni.overlay.sized || oni.overlay.view !== "composer") return;
                tick.composer = test.find(oni.overlay.contentItem);
                test.check(tick.composer.text === "", "draft kept after the X: '" + tick.composer.text + "'");
                // a long quote with room for the closed composer but not the open one
                test.quote = "Five lines of quoted text, long enough to wrap onto several lines when the quote opens. ".repeat(6);
                test.pointerY = oni.overlay.tall - 50 - tick.composer.maxHeight - 18;
                tick.composer.discard();
                break;
            case 10:
                if (oni.overlay) return;
                test.show(test.pointerY);
                break;
            case 11:
                if (!oni.overlay || !oni.overlay.sized || oni.overlay.view !== "composer" || oni.overlay.stageT < 1) return;
                tick.composer = test.find(oni.overlay.contentItem);
                tick.top = oni.overlay.stageBox.y;
                tick.composer.activate("@quote");
                break;
            case 12:
                if (oni.overlay.stageT < 1) return;
                test.check(oni.overlay.stageBox.y === tick.top, "opening the quote moved the composer: " + oni.overlay.stageBox.y + " vs " + tick.top);
                console.log("Oni compose passed");
                Qt.quit();
            }
            ++step;
        }
    }
}
