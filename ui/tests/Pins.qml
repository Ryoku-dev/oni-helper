//@ pragma Env QML_XHR_ALLOW_FILE_READ=1
import QtQuick
import Quickshell
import Lithic

// Exercise the actual selection overlay with the default pins, then a full
// saved set. No pointer movement or menu opening should be needed to see them.
ShellRoot {
    id: test
    OniHelper { id: oni }

    readonly property var ids: ["translate", "explain", "summarize", "improve", "grammar", "shorter", "saved-example", "reply"]
    function show(mode, full) {
        oni.take({ on: true, seq: oni.seq + 2, surface: "pill", keyboard: true,
            anchor: { kind: "pointer", x: 2, y: 220 },
            selection: { mode, text: "Test selection" }, languages: ["Chinese (Traditional)"],
            pins: full ? { read: test.ids } : {},
            actions: test.ids.map(id => ({
                id, title: id, icon: id === "saved-example" ? "saved" : id,
                options: id === "translate" ? ["language"] : []
            })) });
    }
    function check(ok, why) {
        if (!ok) {
            console.error("Pins failed", Lithic.design, why);
            Qt.exit(1);
            throw new Error(why);
        }
    }
    function stored() {
        const x = new XMLHttpRequest();
        x.open("GET", "file://" + (Quickshell.env("XDG_STATE_HOME") || Quickshell.env("HOME") + "/.local/state") + "/oni-helper/pill.json", false);
        x.send();
        try {
            return JSON.parse(x.responseText).uses;
        } catch (err) {
            return -1;
        }
    }
    // a busy computer can take longer than one tick to draw the buttons it just made
    property int late: 0
    function drawn(pill, expected) {
        return expected.every((id, i) => pill.rectOf(id).width > 0 && (i === 0 || pill.rectOf(id).x > pill.rectOf(expected[i - 1]).x)) || ++test.late > 120;
    }
    function checkPins(pill, expected) {
        test.check(pill.pins.length === expected.length, "missing pins");
        let end = 0;
        for (const id of expected) {
            const row = pill.item(id);
            const button = row?.children.find(child => child.glyph);
            test.check(button && button.visible && (pill.labelled ? button.width > button.height : button.width === button.height),
                id + (pill.labelled ? " has no name beside it" : " is not an icon button"));
            if (pill.labelled) {
                const name = [...button.children].find(child => child.full !== undefined);
                test.check(name && name.visible && name.width > 0 && name.width <= pill.labelMax + 1 && name.text.length > 0, id + " name missing or too wide");
            }
            const symbol = button.content.find(child => child.name === button.glyph);
            test.check(symbol && symbol.visible && symbol.implicitWidth > 0 && symbol.implicitWidth <= button.width
                && symbol.name !== "bolt", id + " missing glyph or broken ligature");
            test.check(button.label === (id === "translate" ? "Translate into Chinese (Traditional)" : id), "missing label " + id);
            const rect = pill.rectOf(id);
            test.check(rect.x >= end && rect.x + rect.width <= pill.width, "overlapping or clipped " + id);
            end = rect.x + rect.width;
        }
        test.check(pill.rectOf("more").x >= end && pill.width <= (pill.labelled ? pill.parent.width : 440 * pill.s), "oversize pill");
        const languages = pill.item("translate:list");
        test.check(languages?.visible && languages.label === "Choose a language", "missing language button");
    }

    Component.onCompleted: test.show("read", false)
    Timer {
        id: tick
        property int step: 0
        interval: 16
        repeat: true
        running: true
        onTriggered: {
            const win = oni.overlay;
            if (!win || !win.pillUp || win.pillT <= 0) return;
            const stage = win.contentItem.children.find(item => item.lithicScale);
            const pill = stage.children.find(item => item.pinList);
            if (step === 0) {
                // a new person's pill names its buttons; three uses end that the next time it
                // shows, never under the pointer, and the count is kept on disk
                test.check(pill.uses === 0 && pill.labelled, "a new person sees no names");
                test.checkPins(pill, test.ids.slice(0, 3));
                test.check(pill.rectOf("mark").width > pill.rectOf("mark").height && pill.rectOf("mark").x >= 0, "Ask Oni has no name");
                test.check(pill.rectOf("close").width === pill.rectOf("close").height, "close is labelled");
                for (let i = 0; i < 3; i++)
                    pill.counted();
                test.check(pill.uses === 3 && pill.labelled, "the pill changed shape while shown");
                win.pillUp = false;
                test.show("read", false);
            } else if (step === 1) {
                if (!test.drawn(pill, test.ids.slice(0, 3))) return;
                test.check(!pill.labelled, "three clicks left the names on");
                // written a moment after the third click
                test.check(test.stored() === 3, "the count was not kept: " + test.stored());
                test.checkPins(pill, test.ids.slice(0, 3));
                win.routeKey({ key: Qt.Key_Right });
            } else if (step === 2) {
                if (pill.tipShown !== "translate") return;
                const tip = pill.content.find(item => item.keys);
                test.check(tip.visible && tip.text === "Translate into Chinese (Traditional)" && tip.keys[0] === "1", "translation shortcut tip");
                test.check(pill.x + tip.x >= 0, "clipped translation tip");
                test.show("write", false);
            } else if (step === 3) {
                if (!test.drawn(pill, ["improve", "grammar", "translate"])) return;
                test.checkPins(pill, ["improve", "grammar", "translate"]);
                test.show("read", true);
            } else {
                if (!test.drawn(pill, test.ids)) return;
                test.checkPins(pill, test.ids);
                let chosen = "";
                pill.pin.connect(id => chosen = id);
                test.check(win.routeKey({ key: Qt.Key_8 }) && chosen === "reply", "eighth shortcut");
                console.log("Oni pins passed", Lithic.design);
                Qt.quit();
            }
            ++step;
        }
    }
}
