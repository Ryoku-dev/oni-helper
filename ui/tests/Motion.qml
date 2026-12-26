//@ pragma Env QML_XHR_ALLOW_FILE_READ=1
import QtQuick
import Quickshell
import Lithic

// Run as shell.qml in smoke.sh. Sample the actual Wayland overlay between
// frames, including the daemon's immediate empty response to a dismiss.
ShellRoot {
    id: test
    OniHelper { id: oni }

    function frame(seq, surface, state, selection, status, text) {
        oni.take({ on: true, seq, surface, keyboard: true, selection: selection || {},
            status: status || { ready: true },
            anchor: { kind: "pointer", x: 310, y: 200 },
            copied: surface === "composer" ? "private sample" : "",
            pages: state ? [{ turn: 0, action: "ask", prompt: "Hello", state, text: text || "A reply" }] : [] });
    }
    function check(ok, why) {
        if (!ok) {
            console.error("Motion failed", tick.step, why);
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

    function seen(item, text) {
        return item.visible && (String(item.text || "") === text || Array.from(item.children).some(child => test.seen(child, text)));
    }

    function checkFocus(win) {
        let surface = win.contentItem.Window.window.activeFocusItem;
        while (surface && !surface.step) surface = surface.parent;
        test.check(surface && !surface.ring, "focus ring appeared before keyboard navigation");
        surface.key({ key: Qt.Key_Tab, modifiers: Qt.NoModifier });
        test.check(surface.ring, "Tab failed to show focus");
    }

    Component.onCompleted: test.frame(1, "composer")
    Timer {
        id: tick
        property int step: 0
        property int frames: 0
        property bool copying: false
        property real since: 0
        property real opacity: 1
        property rect bounds
        interval: 16
        repeat: true
        running: true
        onTriggered: {
            const win = oni.overlay;
            switch (step) {
            case 0:
                if (!win || win.stageT !== 1 || win.stageOpacity !== 1) return;
                test.checkFocus(win);
                const clipboard = win.contextChips.find(chip => chip.key === "copied");
                test.check(clipboard && !clipboard.on && !clipboard.text.includes("private sample"), "private clipboard preview");
                win.toggleContext("copied");
                const attached = win.contextChips.find(chip => chip.key === "copied");
                test.check(attached.on && attached.text.includes("private sample"), "attached clipboard preview missing");
                win.toggleContext("copied");
                win.openWindow(win.stageTo, "Hello");
                test.frame(1, "window", "writing");
                break;
            case 1:
                if (win.stageT < 0.25) return;
                test.check(win.writing, "expected streaming chat");
                bounds = win.stageBox;
                win.fold("shrunk");
                test.check(win.stageBox === bounds, "collapse jumped during entry");
                test.check(!win.modal && win.view === "window", "collapse discarded live chat or kept focus");
                break;
            case 2:
                if (win.view !== "shrunk") {
                    if (win.stageT < 1) ++frames;
                    return;
                }
                test.check(frames > 0 && win.writing && !win.modal, "collapse skipped or stopped the stream");
                win.regrow();
                break;
            case 3:
                if (win.stageT !== 1) return;
                test.check(win.view === "window" && win.modal && win.writing, "chat did not resume");
                bounds = win.stageBox;
                if (!win.menuOpen) {
                    Lithic.motionScale = 2;
                    win.pinned = true;
                    win.openMenu("regen", "window");
                    win.outsidePress();
                    test.check(win.pinned && !win.menuOpen && !win.closing, "outside press dismissed pinned chat");
                    win.pinned = false;
                    win.backdropPress(bounds.x + bounds.width / 2, bounds.y + bounds.height / 2);
                    test.check(!win.closing, "blank space inside the bubble counted as an outside press");
                    win.openMenu("regen", "window");
                    return;
                }
                // Let the menu reach its full exit duration so it can outlive the chat.
                if (win.menuR !== 1) return;
                win.backdropPress(1, 1);
                test.check(win.closing && !win.modal && !win.menuOpen, "stream or menu needed a second outside press");
                test.frame(1, "none");
                frames = 0;
                break;
            case 4:
                if (win && win.view !== "") {
                    test.check(win.turns[0]?.text === "A reply", "dismiss cleared the outgoing chat");
                    test.check(!win.modal && !win.loose, "outgoing chat still grabs input");
                    test.check(win.stageBox === bounds, "chat jumped back to the composer");
                    test.check(win.stageOpacity <= opacity, "dismiss reversed");
                    opacity = win.stageOpacity;
                    if (opacity < 1) ++frames;
                    return;
                }
                test.check(frames >= 2 && opacity < 0.15, "chat vanished before its final frames");
                if (oni.up) return;
                test.check(!oni.pages.length, "closed chat retained its answer");
                Lithic.motionScale = 1;
                test.frame(2, "window", "done", {}, undefined, "A long reply\n\n".repeat(60));
                break;
            case 5:
                if (tick.copying) {
                    // the window closes (its fade starts) only after the note
                    if (win && !win.closing) return;
                    test.check(Date.now() - tick.since >= 500, "Copy closed after " + (Date.now() - tick.since) + " ms");
                    test.frame(2, "none");
                    break;
                }
                if (!win || win.stageT !== 1 || win.stageOpacity !== 1) return;
                if (win.answerScroll.end <= 0) return;
                test.check(win.answerScroll.y === 0, "a finished answer opened at its tail: " + win.answerScroll.y);
                test.checkFocus(win);
                const answer = test.find(win.contentItem);
                answer.primaryAction();
                test.check(answer.copiedNote && win.view === "window", "Copy closed with no Copied note");
                tick.since = Date.now();
                tick.copying = true;
                return;
            case 6:
                if (win.stageOpacity === 1) return;
                opacity = win.stageOpacity;
                test.frame(3, "composer", "", { source: "browser", text: "Quoted line", host: "notes.example",
                    title: "Draft notes", url: "https://notes.example/draft" });
                test.check(win.view === "composer" && win.stageOpacity === opacity, "reopen jumped");
                const page = win.contextChips.find(chip => chip.key === "page");
                test.check(page && !page.on && page.text === "Page", "Page must start off");
                win.toggleContext("page");
                const attachedPage = win.contextChips.find(chip => chip.key === "page");
                test.check(attachedPage.on && attachedPage.text === "Page: notes.example", "Page did not name its host");
                test.check(attachedPage.tip === "Draft notes\nhttps://notes.example/draft", "Page did not preview its title and address");
                test.check(win.sendsLine === "Sends: your question \u00b7 your selected text \u00b7 site name \u00b7 page title and address",
                    "the composer did not state what it sends: " + win.sendsLine);
                win.toggleContext("page");
                test.check(win.sendsLine === "Sends: your question \u00b7 your selected text \u00b7 site name",
                    "the sends line ignored the Page chip: " + win.sendsLine);
                break;
            case 7:
                if (win.stageT !== 1) return;
                test.check(win.sendsGap >= 8 * win.s, "the sends line touches the composer's bottom edge: " + win.sendsGap);
                test.check(win.modal && win.stageOpacity === 1, "old close tore down the new surface");
                win.closeAll();
                Lithic.reduceMotion = true;
                test.check(win.view === "", "mid-animation reduction kept moving");
                test.frame(4, "window", "done");
                test.check(win.stageT === 1 && win.view === "window", "reduced motion animated entry");
                test.frame(4, "none");
                test.check(win.view === "" && !win.modal, "daemon dismiss ignored reduced motion");
                break;
            case 8:
                if (oni.up) return;
                oni.drafts = { "": "unsent" };
                test.frame(5, "composer");
                break;
            case 9:
                if (!win || win.view !== "composer") return;
                oni.drafts = {};
                win.origin = "pill";
                win.outsidePress();
                test.check(!win.modal && !win.pillUp && oni.drafts[""] === "unsent", "outside click reopened pill or lost draft");
                break;
            case 10:
                if (oni.up) return;
                test.frame(6, "pill", "", { source: "primary", text: "Old selection", app: "Writer" });
                break;
            case 11:
                if (!win || !win.pillUp) return;
                test.check(win.selSource === "Last selection", "PRIMARY quote claimed to come from the focused app");
                win.openMenu("more", "pill");
                win.openSub("translate");
                win.backdropPress(1, 1);
                test.check(!win.menuOpen && !win.pillUp && !win.modal, "outside press left language menu or pill visible");
                break;
            case 12:
                if (oni.up) return;
                test.frame(7, "composer", "", {}, { ready: false, why: "Sign in to use Ember" });
                break;
            case 13:
                if (!win || win.view !== "composer") return;
                test.check(win.setupLine === "Sign in to use Ember",
                    "the composer hid the reason Oni cannot answer: " + win.setupLine);
                test.frame(8, "composer", "", {}, { ready: false, why: "Sign in to use Ember", instead: { id: "ryoni/pool/auto", name: "Ryoni Auto" } });
                break;
            case 14:
                // a ready model takes typed questions, under its own name
                test.check(win.view === "composer" && win.setupLine === "" && win.modelName === "Ryoni Auto",
                    "the box is not ready to type: " + win.setupLine + " / " + win.modelName);
                test.check(oni.named("run", { prompt: "x" }).shown === "ryoni/pool/auto" && !oni.named("dismiss").shown,
                    "a question goes without the name in the box");
                // a one-press action would send before the name was read
                win.run("explain", win.stageTo, {});
                test.check(win.view === "composer" && win.setupLine === "Sign in to use Ember", "a one-press action went past the reason");
                test.frame(9, "composer", "", {}, { ready: false, why: "Sign in to use Ember", instead: { id: "ryoni/pool/auto", name: "Ryoni Auto" } });
                test.check(win.setupLine === "", "the reason of the last press stays");
                win.run("ask", win.stageTo, { prompt: "What is this?" });
                test.check(win.view === "window", "a typed question was not sent");
                // answered again on another model: the box names that one, also when the chosen one cannot answer
                oni.frame = Object.assign({}, oni.frame, { model: "ryoni/ember/ember", pick: "p1/big", status: { ready: false, why: "Sign in to use Ember" },
                    models: [{ id: "ryoni/ember/ember", name: "Ryoku Ember" }, { id: "p1/big", name: "Big" }] });
                test.check(win.modelName === "Big" && oni.named("followup", { prompt: "x" }).shown === "p1/big",
                    "the box does not name the picked model: " + win.modelName);
                test.check(test.seen(win.contentItem, "Ask Big"), "the field does not name the picked model");
                console.log("Oni motion passed", Lithic.design);
                Qt.quit();
                break;
            }
            ++step;
        }
    }
}
