//@ pragma Env QML_XHR_ALLOW_FILE_READ=1
import QtQuick
import Quickshell
import Lithic
import "helper/look"

// Filter a bottom-edge language picker, then stream into the same answer.
ShellRoot {
    id: test
    OniHelper { id: oni }
    function show(surface, text) {
        oni.take({ on: true, seq: 1, surface, keyboard: true,
            anchor: { kind: "pointer", x: 550, y: 615 },
            selection: { mode: "read", text: "Simple sentence." },
            languages: ["Spanish"], actions: [{ id: "translate", title: "Translate", icon: "translate", options: ["language"] }],
            pages: surface === "window" ? [{ turn: 0, action: "translate", state: "writing", text }] : [] });
    }
    function check(ok, why) {
        if (!ok) {
            console.error("Anchor failed", tick.step, why);
            Qt.exit(1);
            throw new Error(why);
        }
    }
    Component.onCompleted: test.show("pill", "")
    Timer {
        id: tick
        property int step: 0
        property rect bounds
        interval: 90
        repeat: true
        running: true
        onTriggered: {
            const win = oni.overlay;
            if (!win || !win.sized) return;
            const stage = win.contentItem.children.find(item => item.lithicScale);
            const drop = stage.children.find(item => item.body && item.body.kind === "language");
            switch (step) {
            case 0:
                if (win.pillT < 1) return;
                if (Lithic.dark) {
                    test.check(Lithic.contrastRatio(Lithic.fg, Look.bubble) >= 4.5, "low text contrast");
                    test.check(Lithic.contrastRatio(Lithic.ground, Look.menu) < 1.15, "menu too light");
                    test.check(Lithic.contrastRatio(Lithic.ground, Look.bubble) < 1.15, "panel too light");
                }
                win.openMenu("lang", "pill");
                break;
            case 1:
                if (!drop || win.menuR < 1) return;
                bounds = Qt.rect(drop.x, drop.y, drop.width, drop.height);
                for (const c of "spanish") win.routeKey({ key: 0, text: c });
                break;
            case 2:
                test.check(drop.body.flat.length === 1, "filter failed");
                // one match closes the menu round its row, on the side it opened
                test.check(bounds.x === drop.x && bounds.width === drop.width && bounds.y + bounds.height === drop.y + drop.height && drop.height < bounds.height,
                    "language menu moved while filtering: " + bounds + " to " + Qt.rect(drop.x, drop.y, drop.width, drop.height));
                win.openWindow(win.pillRect, "Translate");
                test.show("window", "Working");
                break;
            case 3:
                if (win.stageT !== 1) return;
                bounds = win.stageBox;
                test.show("window", "Long paragraph. ".repeat(180));
                break;
            case 4:
                test.check(bounds === win.stageBox, "answer moved while streaming");
                win.openWindow(win.pillRect, "Translate");
                test.check(win.stageT === 1 && bounds === win.stageBox, "rerun reopened answer");
                win.openDict(win.stageTo);
                break;
            case 5:
                if (win.stageT !== 1) return;
                bounds = win.stageBox;
                test.show("window", "Translation\n/noun/\n" + ("Noun: " + "A sense that wraps. ".repeat(12) + "\n").repeat(3));
                win.openDict(win.stageTo);
                test.check(win.stageT === 1 && bounds === win.stageBox, "dictionary changed position");
                break;
            case 6:
                test.check(bounds === win.stageBox, "dictionary grew past its opening frame");
                console.log("Oni anchors passed");
                Qt.quit();
            }
            ++step;
        }
    }
}
