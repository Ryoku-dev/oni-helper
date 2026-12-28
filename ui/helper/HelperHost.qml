pragma ComponentBehavior: Bound

import QtQuick
import Quickshell
import Quickshell.Wayland
import Lithic
import Ryoku.Ui.Singletons
import "look"
import "placement.js" as Placement
import "languages.js" as Languages
import "thread.js" as Thread
import "keys.js" as KeyHold
import "models.js" as Models
import "job.js" as Job

// The one window Oni Helper draws in: a transparent overlay over the output
// that holds the anchor, taking the pointer only on its surfaces (the mask)
// and the keyboard only on demand. In it: the pill, one menu and the list
// beside it, the stage (composer, answer window, dictionary card, or the
// shrunk "writing…" pill, one at a time, morphing from what opened it), the
// read-aloud pill and a placard. It is built when something shows and goes
// once every fold has finished.
PanelWindow {
    id: win

    property var helper: null
    signal finished()

    readonly property var home: {
        const want = win.helper && win.helper.anchor && win.helper.anchor.output ? String(win.helper.anchor.output) : Wm.focusedOutput;
        const screens = Quickshell.screens;
        for (let i = 0; i < screens.length; i++)
            if (screens[i].name === want) return screens[i];
        return screens.length ? screens[0] : null;
    }
    readonly property real s: Tokens.uiScaleFor(win.home ? win.home.name : "")
    readonly property real wide: win.width
    readonly property real tall: win.height
    // a new window is a placeholder size until the compositor configures it to
    // the output; what it places from the anchor (the pill, a surface growing
    // out of it) waits for that
    readonly property bool sized: !!win.home && Math.abs(win.wide - win.home.width) < 1 && Math.abs(win.tall - win.home.height) < 1
    onSizedChanged: if (win.sized) win.sync()

    screen: win.home
    color: "transparent"
    anchors.top: true
    anchors.bottom: true
    anchors.left: true
    anchors.right: true
    exclusionMode: ExclusionMode.Ignore
    exclusiveZone: 0
    WlrLayershell.layer: WlrLayer.Overlay
    WlrLayershell.namespace: "ryoku-oni-helper"
    // The keyboard. A surface you type in, or a menu, holds it while it shows,
    // and the whole output catches the pointer so a press elsewhere closes it
    // (one window that is both, the shape that keeps keys and click-away
    // working alike on every compositor). The pill alone never takes it; a
    // pinned window, the shrunk pill and the read-aloud pill take it only when
    // pressed, so the page keeps working around them.
    readonly property bool wantsKeys: win.menuOpen || (win.stageNext === "" && (win.view === "composer" || win.view === "dict"
        || (win.view === "window" && !win.pinned) || (win.view === "" && win.pillUp && !win.pillLeaving && win.ring)))
    readonly property bool passiveBrowserPill: win.helper && win.helper.surface === "pill"
        && win.sel.source === "browser" && !win.helper.frame.keyboard
    property int heldSeq: -1
    // the seq an ack is in flight for, so one selection never asks twice
    property int askingSeq: -1
    readonly property bool modal: win.wantsKeys && (!win.passiveBrowserPill || win.heldSeq === win.seenSeq)
    function holdKeys() {
        if (win.askingSeq === win.seenSeq) return;
        const asked = win.seenSeq;
        win.askingSeq = asked;
        // Wait for the daemon before the layer can cause browser blur.
        KeyHold.acquire(win.helper.call, win.seenSeq, seq => win.seenSeq === seq, r => {
            if (win.askingSeq === asked) win.askingSeq = -1;
            if (r.state === "stale") {
                if (win.wantsKeys && win.passiveBrowserPill) win.holdKeys();
                return;
            }
            if (r.state === "refused") return;
            if (!win.wantsKeys) {
                if (r.state === "held") win.helper.call("focus", { seq: win.seenSeq, held: false }, () => {});
                return;
            }
            // a fallback also sent a hold, so releasing it later is the same call
            win.heldSeq = win.seenSeq;
            if (r.state === "fallback") win.note(I18n.tr(r.reason), false);
            win.takeKeys();
        });
    }
    onWantsKeysChanged: {
        if (win.wantsKeys && win.passiveBrowserPill) {
            win.holdKeys();
        } else if (!win.wantsKeys && win.heldSeq >= 0) {
            win.helper.call("focus", { seq: win.heldSeq, held: false }, () => {});
            win.heldSeq = -1;
        }
    }
    readonly property bool catching: win.modal && (!win.stays || win.menuOpen || win.leaving)
    readonly property bool loose: win.stageNext === "" && ((win.view === "window" && win.pinned) || win.view === "shrunk" || win.reading)
    WlrLayershell.keyboardFocus: win.stays && win.keysLent && !win.menuOpen ? WlrKeyboardFocus.OnDemand
        : win.modal ? WlrKeyboardFocus.Exclusive : win.loose ? WlrKeyboardFocus.OnDemand : WlrKeyboardFocus.None
    function takeKeys() { Qt.callLater(win.focusSurface); }

    // the app this surface asks, kept while it folds away; null otherwise
    property var job: null
    // a job that is being looked at or waits for a yes stays up while the
    // person uses the app under it: no click-away, and only it takes the pointer
    readonly property string jobStage: win.job && win.view === "window" ? Job.stage(win.shown, win.pending) : ""
    readonly property bool stays: win.jobStage !== "" && (win.jobStage === "looking" || !!(win.shown && win.shown.plan))
    // the pointer left a staying job for the app: the keyboard goes with it
    property bool keysLent: false
    onStaysChanged: if (win.stays) win.keep()
    // The pointer is outside, but nobody moved it there: the bubble changed its shape, or a plan
    // drawn in the app's window ended. Whoever types on is still in the bubble; whoever
    // reaches for the app, where its own Undo is, moves the pointer first.
    property bool leaving: false
    property var leftAt: null
    function keep() { win.keysLent = false; win.leaving = false; win.leftAt = null; }
    function lend() { win.leaving = false; win.keysLent = true; }
    function pointerAt(x, y) {
        if (!win.leaving || win.menuOpen) return;
        const b = win.stageBox;
        if (x >= b.x && x < b.x + b.width && y >= b.y && y < b.y + b.height) return;
        if (win.leftAt === null) win.leftAt = Qt.point(x, y);
        else if (win.leftAt.x !== x || win.leftAt.y !== y) win.lend();
    }
    Timer { id: reshaped; interval: 300 }
    onJobStageChanged: {
        reshaped.restart();
        // keysLent: the person is at work in the app already, and an end is no reason to take the keyboard from it
        if (["done", "failed", "undone"].indexOf(win.jobStage) >= 0 && win.shown.plan.drawn && !overJob.hovered && !win.keysLent) {
            win.keep();
            win.leaving = true;
        }
    }

    // ── what shows
    property string view: ""                 // pill | composer | window | dict | shrunk
    property string origin: "pill"           // what the stage came from: pill | composer | gesture | menu
    property bool pillUp: false
    property string menu: ""                 // more | close | lang | regen | model | actions | voices | dictLang
    property string menuOwner: ""
    property string sub: ""                  // a menu row whose list is open
    property bool reading: false
    property bool ring: false
    property bool pinned: false
    property int expectPage: -1              // the page a run just asked for, until the frame shows it
    property string pendingTitle: ""
    property var context: ({ screen: false, copied: false })

    readonly property var sel: win.helper ? win.helper.selection : ({})
    readonly property string selText: String(win.sel.text || "")
    readonly property string selSource: win.sel.source === "primary" ? I18n.tr("Last selection") : String(win.sel.host || win.sel.app || "")
    readonly property bool hasSel: win.selText.length > 0
    readonly property var anchor: {
        const a = win.helper ? win.helper.anchor : null;
        // A desktop drag has no rectangle: keep clear of the lines above the pointer.
        if (a && a.kind !== "probe") return win.hasSel && !a.rect ? Object.assign({ reach: Math.round(72 * win.s) }, a) : a;
        return { x: win.wide / 2, y: win.tall / 3, rect: null, kind: "pointer" };
    }

    // ── pins and the menu, from the daemon's actions
    function actionOf(id) {
        const list = win.helper ? win.helper.actions : [];
        for (let i = 0; i < list.length; i++)
            if (list[i].id === id) return list[i];
        return null;
    }
    function optionOf(a, o) { return !!(a && a.options && a.options.indexOf(o) >= 0); }
    // The engine names an action's icon by what it does; the glyph is the design's
    // (a name the symbol font does not know would draw as its letters)
    readonly property var glyphs: ({
        translate: "translate", explain: "lightbulb", summarize: "summarize", answer: "help",
        code: "code", improve: "auto_fix_high", grammar: "spellcheck", shorter: "short_text",
        longer: "notes", reply: "reply", ask: "chat", saved: "bookmark"
    })
    function glyphOf(a) { return win.glyphs[a && a.icon] || "bolt"; }
    readonly property var pinIds: {
        const p = win.helper && win.helper.frame.pins ? win.helper.frame.pins[win.helper.mode] : null;
        return p && p.length ? p : (win.helper && win.helper.mode === "write" ? ["improve", "grammar", "translate"] : ["translate", "explain", "summarize"]);
    }
    readonly property var pins: {
        const out = [];
        for (let i = 0; i < win.pinIds.length; i++) {
            const a = win.actionOf(win.pinIds[i]);
            if (!a) continue;
            out.push({ id: a.id, glyph: win.glyphOf(a), title: a.title || a.id, list: win.optionOf(a, "language") ? "language" : "" });
        }
        return out;
    }
    readonly property string language: win.helper ? String(win.helper.languages[0] || "English") : "English"
    function toneTitle(t) {
        const names = { professional: I18n.tr("Professional"), casual: I18n.tr("Casual"), friendly: I18n.tr("Friendly"), confident: I18n.tr("Confident"), direct: I18n.tr("Direct") };
        return names[t] || t;
    }
    readonly property var menuRows: {
        const list = win.helper ? win.helper.actions : [];
        const pinned = win.pinIds;
        const row = a => ({
            key: a.id, glyph: win.glyphOf(a), text: a.title || a.id,
            value: win.optionOf(a, "language") ? win.language : win.optionOf(a, "tone") ? win.toneTitle(win.helper.tone) : "",
            sub: win.optionOf(a, "language") || win.optionOf(a, "tone"),
            pinnable: true, pinned: pinned.indexOf(a.id) >= 0
        });
        const top = [{ key: "@read", glyph: "volume_up", text: I18n.tr("Read aloud"), value: String(win.helper && win.helper.speak.voice || ""), sub: true, pinnable: false }];
        const reading = [], writing = [], saved = [];
        for (let i = 0; i < list.length; i++) {
            const a = list[i];
            if (a.id === "ask") continue;
            if (a.kind === "saved") saved.push(row(a));
            else if (a.id === "translate") top.push(row(a));
            else if (a.mode === "write") writing.push(row(a));
            else reading.push(row(a));
        }
        writing.push({ key: "@copy", glyph: "content_copy", text: I18n.tr("Copy"), pinnable: false });
        writing.push({ key: "@keep", glyph: "bookmark_add", text: I18n.tr("Keep excerpt"), pinnable: false });
        let out = top;
        if (reading.length) out = out.concat([{ key: "-" }], reading);
        out = out.concat([{ key: "-" }], writing);
        if (saved.length) out = out.concat([{ key: "-" }], saved);
        return out;
    }

    // ── the answer as the window shows it
    readonly property bool pending: win.expectPage >= 0
    readonly property var shown: win.pending ? null : (win.helper ? win.helper.page : null)
    readonly property string phase: win.pending ? "writing" : win.turns.length ? String(win.turns[win.turns.length - 1].state || "writing") : "done"
    readonly property bool writing: win.phase === "writing"
    // what a call just asked for, shown at once until the frame has it:
    // { kind: run | follow | edit | regen, prompt, title }
    property var pendingTurn: null
    readonly property var turns: win.helper ? Thread.turns(win.helper.pages, win.helper.pageIndex, win.pending ? win.pendingTurn : null) : []
    function expect(kind, prompt) {
        win.pendingTurn = { kind: kind, prompt: prompt || "", title: prompt || "" };
        win.expectPage = 1e9;
    }
    function settleCall(ok, value, error) {
        if (win.closing || !win.pending) return;
        if (ok) {
            win.expectPage = Number(value && value.page !== undefined ? value.page : -1);
            win.settlePending();
        } else {
            win.expectPage = -1;
            if (error) win.note(String(error), false);
        }
    }
    Connections {
        target: win.helper
        function onPageIndexChanged() { win.settlePending(); }
        function onPagesChanged() { win.settlePending(); }
    }
    function settlePending() {
        if (win.expectPage >= 0 && win.helper.pages.length > win.expectPage && win.helper.pageIndex === win.expectPage)
            win.expectPage = -1;
    }

    // ── geometry
    readonly property real m: Placement.margin * win.s
    readonly property var pillAt: Placement.pill(win.anchor, pill.width, pill.height, win.wide, win.tall, win.s)
    readonly property rect pillRect: Qt.rect(win.pillAt.x, win.pillAt.y, pill.width, pill.height)

    // the stage: from (what opened it) to (where it settles), and how far along
    property rect stageFrom
    property rect exitRect
    property bool fromPill: false            // the stage grew out of the pill (the pill hides as it goes)
    property real stageT: 0
    readonly property var morphCurve: Spatial.curve(Look.unfoldCurve)
    readonly property real stageM: win.morphCurve(win.stageT)
    property string stageNext: ""            // close | pill | shrunk while leaving
    readonly property bool closing: win.stageNext === "close"
    property real stageOpacity: 1
    property real winX: 0
    property real winY: 0
    property real winW: Math.round(504 * win.s)
    property real winH: 0
    property bool handled: false             // being dragged or resized: no easing
    property real readX: 0
    property real readY: 0

    readonly property real composerW: composerSize.width
    readonly property rect stageTo: {
        if (win.closing || win.stageNext === "shrunk") return win.exitRect;
        if (win.view === "composer") {
            const at = win.origin === "gesture" || !win.anchor.rect
                ? Placement.atPointer(win.anchor, composerSize.width, composerSize.tallest, win.wide, win.tall, win.s)
                : Placement.settle(win.stageFrom.x, win.stageFrom.y, composerSize.width, composerSize.tallest, win.wide, win.tall, win.s);
            return Qt.rect(at.x, at.y, composerSize.width, composerSize.height);
        }
        if (win.view === "window") return Qt.rect(win.winX, win.winY, win.winW, win.winH);
        if (win.view === "dict") return Qt.rect(win.winX, win.winY, dictSize.width, dictSize.height);
        if (win.view === "shrunk") return Qt.rect(win.winX, win.winY, compact.width, compact.height);
        return win.stageFrom;
    }
    // stand-ins that measure what a surface wants before it is shown
    // `tallest` is what the composer reaches with a full input: placing by it keeps the top still while typing
    Item { id: composerSize; visible: false; readonly property real tallest: stageLoader.item && win.view === "composer" ? stageLoader.item.maxHeight : height; width: stageLoader.item && win.view === "composer" ? stageLoader.item.width : Math.round(504 * win.s); height: stageLoader.item && win.view === "composer" ? stageLoader.item.height : Math.round(120 * win.s) }
    Item { id: dictSize; visible: false; width: stageLoader.item && win.view === "dict" ? stageLoader.item.width : Math.round(380 * win.s); height: stageLoader.item && win.view === "dict" ? stageLoader.item.height : Math.round(200 * win.s) }

    // Only settle a drag. Streaming and control changes scroll inside the
    // viewport that was placed when the answer opened.
    function ease(prop, value) {
        const spring = prop === "winY" ? ySpring : xSpring;
        if (Look.still || win.handled || win.stageT < 1) {
            spring.stop();
            win[prop] = value;
            return;
        }
        if (win[prop] === value) return;
        spring.to = value;
        spring.restart();
    }
    SpringAnimation { id: ySpring; target: win; property: "winY"; spring: Look.springDefault.spring; damping: Look.springDefault.damping; epsilon: 0.25 }
    SpringAnimation { id: xSpring; target: win; property: "winX"; spring: Look.springDefault.spring; damping: Look.springDefault.damping; epsilon: 0.25 }

    // ── motion: one value per moving part, each eased by its design
    property real pillT: 0                   // the pill's arrival 0..1
    property bool pillLeaving: false
    property real menuR: 0
    property real menuBend: 1
    property real subR: 0
    property real subBend: 1

    NumberAnimation {
        id: pillIn
        target: win; property: "pillT"; to: 1
        duration: Look.dur(Look.pillInMs)
        easing.type: Easing.BezierSpline; easing.bezierCurve: Look.pillInCurve.concat([1, 1])
    }
    SpringAnimation {
        id: pillSpring
        target: win; property: "pillT"; to: 1
        spring: Look.springFast.spring; damping: Look.springFast.damping; epsilon: Look.springFast.epsilon
    }
    NumberAnimation {
        id: pillOut
        target: win; property: "pillT"; to: 0
        duration: Look.dur(Look.pillOutMs)
        easing.type: Easing.BezierSpline; easing.bezierCurve: Look.pillOutCurve.concat([1, 1])
        onFinished: {
            win.pillUp = false;
            win.pillLeaving = false;
            win.checkDone();
        }
    }
    function showPill() {
        pillOut.stop();
        win.pillLeaving = false;
        if (!win.pillUp) win.pillT = 0;
        win.pillUp = true;
        if (Look.still) { win.pillT = 1; return; }
        if (Look.pillSprings) pillSpring.restart(); else pillIn.restart();
    }
    function hidePill() {
        if (!win.pillUp || win.pillLeaving) return;
        pillIn.stop();
        pillSpring.stop();
        win.pillLeaving = true;
        if (Look.still) { win.pillT = 0; pillOut.finished(); return; }
        pillOut.restart();
    }

    NumberAnimation {
        id: menuAnim
        target: win; property: "menuR"
        property string after: ""
        onFinished: {
            if (win.menuR <= 0) {
                win.menu = "";
                win.menuOwner = "";
                win.sub = "";
                win.subR = 0;
                win.checkDone();
            }
        }
    }
    function openMenu(kind, owner) {
        if (win.menu === kind && win.menuOwner === owner && win.menuR > 0 && menuAnim.to === 1) {
            win.closeMenu();
            return;
        }
        win.closeSub(true);
        const fresh = win.menu !== kind || win.menuOwner !== owner;
        win.menu = kind;
        win.menuOwner = owner;
        if (fresh) win.menuR = 0;
        win.menuBend = Look.menuBends ? 1 : 0;
        menuAnim.stop();
        menuAnim.to = 1;
        menuAnim.duration = Look.dur(Look.menuOpenMs);
        menuAnim.easing.type = Easing.BezierSpline;
        menuAnim.easing.bezierCurve = Look.menuOpenCurve.concat([1, 1]);
        if (Look.still) win.menuR = 1; else menuAnim.start();
        stage.forceActiveFocus();
    }
    function closeMenu() {
        if (!win.menuOpen) return;
        win.closeSub(true);
        // The chat that owns this menu can finish fading before the menu does.
        menuDrop.exitTrigger = menuDrop.trigger;
        win.menuBend = Look.menuBends ? -1 : 0;
        menuAnim.stop();
        menuAnim.to = 0;
        menuAnim.duration = Look.dur(Look.menuCloseMs * Math.max(0.3, win.menuR));
        menuAnim.easing.type = Easing.BezierSpline;
        menuAnim.easing.bezierCurve = Look.menuCloseCurve.concat([1, 1]);
        if (Look.still || win.menuR <= 0) { win.menuR = 0; menuAnim.finished(); } else menuAnim.start();
        win.focusSurface();
    }
    NumberAnimation {
        id: subAnim
        target: win; property: "subR"
        onFinished: if (win.subR <= 0) win.sub = ""
    }
    function openSub(key) {
        if (win.sub === key) { win.closeSub(false); return; }
        win.sub = key;
        win.subR = 0;
        win.subBend = Look.menuBends ? 1 : 0;
        subAnim.stop();
        subAnim.to = 1;
        subAnim.duration = Look.dur(Look.subOpenMs);
        subAnim.easing.type = Easing.BezierSpline;
        subAnim.easing.bezierCurve = Look.menuOpenCurve.concat([1, 1]);
        if (Look.still) win.subR = 1; else subAnim.start();
    }
    function closeSub(now) {
        if (win.sub === "") return;
        if (now || Look.still) { subAnim.stop(); win.subR = 0; win.sub = ""; return; }
        win.subBend = Look.menuBends ? -1 : 0;
        subAnim.stop();
        subAnim.to = 0;
        subAnim.duration = Look.dur(Look.subCloseMs);
        subAnim.easing.type = Easing.BezierSpline;
        subAnim.easing.bezierCurve = Look.menuCloseCurve.concat([1, 1]);
        subAnim.start();
    }

    // An anchored surface reverses its actual timeline. A dismissed chat
    // has no opener left, so use the desktop dialog exit on its last frame.
    NumberAnimation {
        id: stageAnim
        target: win; property: "stageT"
        onFinished: {
            if (win.stageNext === "shrunk") {
                win.view = "shrunk";
                win.stageT = 1;
            } else if (win.stageNext === "pill") {
                win.view = "";
                if (!win.pillUp) win.showPill();
            } else if (win.fromPill) {
                win.pillUp = false;
                win.pillT = 0;
            }
            win.stageNext = "";
            if (win.view === "") win.focusSurface();
        }
    }
    NumberAnimation {
        id: fade
        target: win; property: "stageOpacity"
        easing.type: Easing.BezierSpline
        easing.bezierCurve: fade.to === 1 ? Lithic.curveTint : Lithic.curve
        onFinished: {
            if (!win.closing) return;
            win.view = "";
            win.stageNext = "";
            win.checkDone();
        }
    }
    Connections {
        target: Lithic
        function onReduceMotionChanged() {
            if (!Lithic.reduceMotion) return;
            for (const motion of [stageAnim, fade, menuAnim, subAnim, pillIn, pillOut])
                if (motion.running) motion.complete();
            for (const spring of [pillSpring, xSpring, ySpring]) {
                if (!spring.running) continue;
                spring.stop();
                win[spring.property] = spring.to;
            }
        }
    }
    function fadeTo(value) {
        fade.stop();
        fade.to = value;
        const style = Lithic.style;
        const enter = style.look.layer ? style.motion.effects : style.motion.dialogIn;
        fade.duration = Look.dur((value ? enter : style.motion.dialogOut) * Math.abs(win.stageOpacity - value));
        if (fade.duration <= 0) {
            win.stageOpacity = value;
            fade.finished();
        } else fade.start();
    }
    function unfold(view, from) {
        stageAnim.stop();
        const reopening = win.closing;
        const unanchored = win.view === "" && !win.pillUp;
        win.fromPill = win.pillUp && Math.abs(from.x - win.pillRect.x) < 0.5 && Math.abs(from.y - win.pillRect.y) < 0.5
            && Math.abs(from.width - win.pillRect.width) < 0.5;
        win.stageFrom = reopening ? win.stageBox : from;
        win.stageNext = "";
        win.view = view;
        if (unanchored) {
            win.stageT = 1;
            win.stageOpacity = 0;
            win.fadeTo(1);
            return;
        }
        win.stageT = 0;
        if (reopening) win.fadeTo(1);
        else if (!fade.running) win.stageOpacity = 1;
        stageAnim.to = 1;
        stageAnim.duration = Look.dur(Look.unfoldMs);
        if (Look.still) { win.stageT = 1; stageAnim.finished(); } else stageAnim.start();
    }
    function fold(next) {
        if (win.view === "" || win.closing || win.stageNext === (next || "close")) return;
        win.closeMenu();
        stageAnim.stop();
        ySpring.stop();
        xSpring.stop();
        win.exitRect = next === "shrunk" ? win.stageBox : win.stageTo;
        win.stageNext = next || "close";
        if (win.closing) {
            win.fadeTo(0);
            return;
        }
        if (next === "shrunk") {
            win.stageFrom = Qt.rect(win.winX, win.winY, compact.width, compact.height);
            win.fromPill = false;
            win.stageT = 1;
        } else if (win.fromPill) {
            pillOut.stop();
            win.pillLeaving = false;
            win.pillUp = true;
            win.pillT = 1;
        }
        stageAnim.to = 0;
        stageAnim.duration = Look.dur(Look.foldMs * win.stageT);
        if (Look.still || win.stageT <= 0) { win.stageT = 0; stageAnim.finished(); } else stageAnim.start();
    }
    // the pill hides as the surface it opened leaves it
    readonly property real pillShown: win.fromPill && (win.view === "composer" || win.view === "dict" || win.view === "window")
        ? Spatial.openerShown(win.stageM) : 1

    // ── everything gone: the window can go
    function checkDone() {
        Qt.callLater(() => {
            if (win.view === "" && !win.pillUp && win.menu === "" && !win.reading && !placard.opened && !stageAnim.running)
                win.finished();
        });
    }

    // ── the daemon asks for a surface
    property int seenSeq: -1
    function sync() {
        const h = win.helper;
        if (!h || !h.on || !win.sized) return;
        const seq = Number(h.frame.seq || 0);
        const fresh = seq !== win.seenSeq;
        win.seenSeq = seq;
        const want = h.surface;
        if (fresh) {
            win.ring = h.frame.keyboard === true;
            win.pressed = false;
            win.expectPage = -1;
            if (want === "pill") {
                // a new selection: the pill; a pinned window stays
                if (win.view !== "" && !(win.view === "window" && win.pinned)) win.fold("");
                win.closeMenu();
                win.showPill();
                if (win.ring) { pill.cursor = "mark"; win.takeKeys(); stage.forceActiveFocus(); }
            } else if (want === "composer") {
                win.job = h.frame.ask || null;
                win.closeMenu();
                win.pinned = false;
                win.context = { screen: false, copied: false, image: !!win.sel.hasImage };
                win.origin = win.hasSel ? "selection" : "gesture";
                win.pillUp = false;
                const a = win.anchor;
                const from = win.hasSel ? win.pillRect : Qt.rect(a.x - 2, a.y, 4, 4);
                win.unfold("composer", from);
                win.takeKeys();
            } else if (want === "window") {
                win.job = h.frame.ask || null;
                win.closeMenu();
                win.openWindow(win.pillUp ? win.pillRect : Qt.rect(win.anchor.x, win.anchor.y, 4, 4), String(h.page ? h.page.title || "" : ""));
            }
        }
    }
    function daemonClosed() {
        if (win.closing) return;
        // The daemon closed it (Esc, the shortcut, a selection that went away): keep the draft.
        win.rememberDraft();
        win.closeLocal();
    }
    Connections {
        target: win.helper
        function onFrameChanged() { win.sync(); }
        function onSaidSeqChanged() { win.note(win.helper.said, win.helper.saidUndo, win.helper.saidPutBack); }
    }
    Component.onCompleted: {
        win.seenSeq = win.helper.doneSeq;
        win.sync();
        if (win.helper.said !== "") win.note(win.helper.said, win.helper.saidUndo, win.helper.saidPutBack);
    }

    // ── what the surfaces ask for
    function run(id, from, extra) {
        win.job = null;
        // the model cannot answer: say why in place, with another model one
        // step away, never a silent switch. A typed question had the name in sight
        if (win.helper.status.ready === false && !(win.standIn && extra && extra.prompt)) {
            win.pressed = true;
            win.closeMenu();
            if (win.pillUp) win.origin = "pill";
            win.unfold("composer", from);
            win.takeKeys();
            return;
        }
        const a = win.actionOf(id);
        const args = Object.assign({ action: id }, extra || {});
        // the window's title is the action's name, not its id
        if (!args.title && a && a.title) args.title = String(a.title);
        if (win.optionOf(a, "language") && !args.language) args.language = win.language;
        if (id === "translate" && !(extra && extra.title)) args.title = win.translateTitle(args.language);
        if (win.optionOf(a, "tone") && !args.tone) args.tone = win.helper.tone;
        const dict = id === "translate" && Languages.isWord(win.selText) && !args.prompt;
        win.pendingTurn = { kind: "run", prompt: args.prompt || "", title: args.prompt || args.title || id };
        win.expectPage = 1e9;
        const seq = win.seenSeq;
        // opened first: a refusal can come before call() returns
        if (dict) win.openDict(from);
        else win.openWindow(from, args.prompt ? args.prompt : (a ? a.title : id));
        win.helper.call("run", args, (ok, value, error) => {
            if (win.closing || win.view === "" || win.seenSeq !== seq) return;
            if (ok) {
                win.expectPage = Number(value && value.page !== undefined ? value.page : -1);
                win.settlePending();
            } else {
                win.expectPage = -1;
                win.note(String(error || I18n.tr("Oni could not start the answer.")), false);
                // typed words go back to the box they came from
                if (args.prompt) {
                    win.helper.drafts = Object.assign({}, win.helper.drafts, { [win.draftKey]: args.prompt });
                    win.unfold("composer", win.stageBox);
                    win.takeKeys();
                } else win.fold(win.pillUp ? "pill" : "");
            }
        });
    }
    // as tall as what it holds, moved up when that would leave the screen
    function fitJob(height) {
        win.winH = Math.min(win.tall - 2 * win.m, height);
        win.winY = Placement.clampY(win.winY, win.winH, win.tall, win.m);
    }
    function askApp(text) {
        win.helper.lastQuestion = text;
        win.forgetDraft();
        win.pendingTurn = { kind: "run", prompt: text, title: text };
        win.expectPage = 1e9;
        const seq = win.seenSeq;
        const from = win.stageTo;
        win.openWindow(from, text);
        win.helper.call("run", { prompt: text }, (ok, value, error) => {
            if (win.closing || win.view === "" || win.seenSeq !== seq) return;
            win.settleCall(ok, value, error);
            if (ok) return;
            // refused: back to the box with the question still in it
            win.helper.drafts = Object.assign({}, win.helper.drafts, { [win.draftKey]: text });
            win.unfold("composer", win.stageBox);
            win.takeKeys();
        });
    }
    function openWindow(from, title) {
        win.pendingTitle = title || "";
        win.keysLent = false;
        win.closeMenu();
        if (win.view === "window" && !win.closing) { win.takeKeys(); return; }
        win.winW = Math.min(win.wide - 2 * win.m, win.job ? Math.round(440 * win.s)
            : Math.max(Math.round(400 * win.s), win.helper.winWidth || Math.round(504 * win.s)));
        const h = Math.min(win.job ? Math.round(230 * win.s) : win.helper.winHeight || Math.round((win.hasSel ? 346 : 400) * win.s), win.tall - 2 * win.m);
        const at = Placement.grow(from.x, from.y, win.winW, h, win.wide, win.tall, win.anchor, win.s, 300);
        win.winX = win.job ? Placement.hold(from.x, from.width, win.winW, win.anchor, win.wide, win.s) : at.x;
        win.winY = at.y;
        win.winH = at.h;
        win.unfold("window", from);
        win.takeKeys();
    }
    function openDict(from) {
        win.closeMenu();
        if (win.view === "dict" && !win.closing) { win.takeKeys(); return; }
        const at = Placement.grow(from.x, from.y, Math.round(380 * win.s), Math.round(300 * win.s), win.wide, win.tall, win.anchor, win.s, 230);
        win.winH = at.h;
        win.winX = at.x;
        win.winY = at.y;
        win.unfold("dict", from);
        win.takeKeys();
    }
    // a model that may take typed questions while there is no Ember
    readonly property bool standIn: !!win.helper.status.instead
    // the box stands here for a one-press action, which only the chosen model may answer
    property bool pressed: false
    readonly property string modelName: win.helper.status.ready === false && !win.standIn && !win.helper.frame.pick
        ? I18n.tr("Choose a model") : String(win.helper.modelNow.name || win.helper.status.model)
    function rememberDraft() {
        const it = stageLoader.item;
        if (win.view !== "composer" || !it || win.sel.hasImage) return;
        const drafts = Object.assign({}, win.helper.drafts);
        if (it.hasText) drafts[win.draftKey] = it.text;
        else delete drafts[win.draftKey];
        win.helper.drafts = drafts;
    }
    function forgetDraft() {
        const drafts = Object.assign({}, win.helper.drafts);
        delete drafts[win.draftKey];
        win.helper.drafts = drafts;
    }
    // a half-written question belongs to its selection, or to its app; one about a
    // picture only to the box it was typed in
    readonly property string draftKey: win.job ? "ask:" + win.job.app : win.sel.hasImage ? "image:" + win.seenSeq : win.selText
    function openApps() {
        Quickshell.execDetached(["ryoku-shell", "hub", "open", "ryoku-apps"]);
        win.closeAll();
    }
    // Ryoni opens on top; a pinned answer stays where it is
    function openSettings() {
        win.rememberDraft();
        Quickshell.execDetached(["oni-helper", "settings"]);
        if (!win.pinned) win.closeAll();
    }
    // Ember's fixes: the Ryoku Account page, or its plans
    function openAccount(action) {
        if (action === "ember-plan") Qt.openUrlExternally("https://ai.ryoku.dev/pricing");
        else Quickshell.execDetached(["ryoku-shell", "hub", "open", "ryoku-account"]);
    }
    function closeAll(forget) {
        if (win.closing) return;
        if (forget === true) win.forgetDraft(); else win.rememberDraft();
        // Dismiss cancels the stream atomically in the daemon.
        win.helper.call("dismiss");
        win.closeLocal();
    }
    // the surfaces go now, the daemon's state once the call answered
    function closeAfter(method, args) {
        win.helper.finish(method, args || {});
        win.closeLocal();
    }
    function closeLocal() {
        win.closeMenu();
        win.fold("");
        win.hidePill();
        win.reading = false;
        win.pinned = false;
        win.checkDone();
    }
    function regrow() {
        const r = win.stageTo;
        win.origin = "shrunk";
        win.unfold("window", r);
        win.takeKeys();
        win.lookJob();
    }
    // the job may have been put back in the app's own window meanwhile
    function lookJob() {
        const page = win.job ? win.shown : null;
        if (page && page.undo && page.plan) win.helper.call("lookPlan", { plan: page.plan.id });
    }
    function speakText(text) {
        win.readX = win.pillAt.x;
        win.readY = win.pillAt.y;
        win.reading = true;
        win.helper.call("speak", { text: text });
    }
    function copy(text, close) {
        const args = text ? { text: text } : {};
        if (close) win.closeAfter("copy", args);
        else win.helper.call("copy", args);
    }
    function menuRow(key) {
        switch (key) {
        case "@read":
            win.closeMenu();
            win.hidePill();
            win.view = "";
            win.speakText(win.selText);
            return;
        case "@copy":
            win.copy(win.selText, true);
            return;
        case "@keep":
            win.closeAfter("keep");
            return;
        }
        win.run(key, win.menuOwner === "pill" ? win.pillRect : win.stageTo, {});
    }
    function pinToggle(key) {
        const on = win.pinIds.indexOf(key) < 0;
        win.helper.call("pin", { id: key, mode: win.helper.mode, on: on });
    }
    function translateTitle(name) { return I18n.tr("Translate to %1").arg(name); }
    function pickLanguage(name) {
        win.helper.call("setLanguage", { language: name });
        const owner = win.menuOwner;
        win.closeMenu();
        // from the answer's header: the same text again, as the next page
        if (owner === "window" && win.view === "window") {
            win.expect("regen", "");
            win.helper.call("regenerate", { language: name, title: win.translateTitle(name) }, win.settleCall);
            return;
        }
        win.run("translate", owner === "pill" ? win.pillRect : win.stageTo, { language: name });
    }
    function pickTone(t) {
        win.helper.rememberTone(t);
        const key = win.sub;
        const from = win.menuOwner === "pill" ? win.pillRect : win.stageTo;
        win.closeMenu();
        win.run(key, from, { tone: t });
    }
    // A chip's pick is the model every surface uses next; Regenerate's ▾
    // answers once on the one picked and keeps the shared choice.
    function pickModel(id) {
        const kind = win.menu;
        win.closeMenu();
        if (id === "@settings") { win.openSettings(); return; }
        if (id === "@save") {
            const p = win.shown ? String(win.shown.prompt || win.shown.title || "") : "";
            if (p) win.helper.call("saveAction", { title: p.length > 40 ? p.slice(0, 39) + "…" : p, prompt: p, mode: "both" });
            return;
        }
        const call = Models.call(kind, id);
        if (!call) return;
        if (call.method === "regenerate") {
            win.expect("regen", "");
            win.helper.call("regenerate", call.args, win.settleCall);
            return;
        }
        const answered = win.view === "window" && !win.job && win.turns.length > 0;
        // a failed answer is asked again on the model picked to replace it
        const retry = win.view === "window" && win.phase === "error";
        // the picked row names the note: the reply can beat the frame that moves modelNow
        const picked = Models.row(win.helper.modelGroups, id);
        const name = picked ? picked.name : id;
        win.helper.call("setTarget", call.args, (ok, value, error) => {
            if (!ok) win.note(String(error || I18n.tr("Could not change the model.")), false);
            else if (retry) {
                win.expect("regen", "");
                win.helper.call("regenerate", { shown: id }, win.settleCall);
            } else if (answered) win.note(I18n.tr("Next answers use %1. Regenerate to try it here.").arg(name), false);
        });
    }
    function sendQuestion(text) {
        win.helper.lastQuestion = text;
        const args = { action: "ask", prompt: text };
        if (win.context.copied) args.copied = true;
        if (win.context.screen) args.context = ["screen"];
        if (win.context.image) args.imageSeq = win.seenSeq;
        if (win.context.page) args.pageSeq = win.seenSeq;
        win.forgetDraft();
        win.run("ask", win.stageTo, args);
    }
    function toggleContext(key) {
        const next = Object.assign({}, win.context);
        next[key] = !next[key];
        win.context = next;
    }
    // What one Send carries, in the composer's own words.
    readonly property var answerScroll: stageLoader.item && stageLoader.item.scroll ? stageLoader.item.scroll : ({ y: 0, end: 0 })
    readonly property string sendsLine: String(stageLoader.item && stageLoader.item.sendsLine || "")
    // The gate's own sentence, as the composer shows it while Oni cannot answer.
    readonly property real sendsGap: Number(stageLoader.item && stageLoader.item.sendsGap || 0)
    readonly property string setupLine: String(stageLoader.item && stageLoader.item.setup || "")
    readonly property var contextChips: {
        const out = [];
        // an app is told where the person is and nothing else
        if (win.job) return out;
        if (win.sel.source === "browser" && win.sel.url) {
            const on = !!win.context.page;
            const host = String(win.sel.host || "");
            out.push({ key: "page", glyph: "language", on,
                text: on ? I18n.tr("Page: %1").arg(host) : I18n.tr("Page"),
                tip: [win.sel.title, win.sel.url].filter(Boolean).join("\n") });
        }
        if (win.hasSel) return out;
        if (win.sel.hasImage) {
            out.push({ key: "image", glyph: "image", text: I18n.tr("Image"), on: win.context.image });
            return out;
        }
        out.push({ key: "screen", glyph: "desktop_windows", text: I18n.tr("Screen"), on: win.context.screen });
        if (win.helper && win.helper.frame.copied) {
            const chars = Array.from(String(win.helper.frame.copied).replace(/\s+/g, " ").trim());
            const preview = chars.slice(0, 16).join("") + (chars.length > 16 ? "…" : "");
            const label = win.context.copied ? I18n.tr("Clipboard: %1").arg(preview) : I18n.tr("Clipboard");
            out.push({ key: "copied", glyph: "content_paste", text: label, on: win.context.copied });
        }
        return out;
    }

    // ── keys
    // a menu folding away no longer holds the keys: they go back to the surface
    readonly property bool menuOpen: win.menu !== "" && menuAnim.to > 0
    function focusSurface() {
        if (win.stageNext !== "") return;
        if (win.menuOpen) { stage.forceActiveFocus(); return; }
        const it = stageLoader.item;
        if (win.view === "composer" && it) it.focusInput();
        else if (win.view === "window" && win.job && it && it.focusCursor) it.focusCursor();
        else if ((win.view === "window" || win.view === "dict") && it) it.forceActiveFocus();
        else if (win.reading) readPill.forceActiveFocus();
        else stage.forceActiveFocus();
    }
    function routeKey(event) {
        if (win.sub !== "" && subLoader.item) {
            if (event.key === Qt.Key_Escape || event.key === Qt.Key_Left) { win.closeSub(false); return true; }
            if (subLoader.item.key(event)) return true;
        }
        if (win.menuOpen && menuLoader.item) {
            if (event.key === Qt.Key_Escape && !menuLoader.item.holdsEscape) { win.closeMenu(); return true; }
            if (menuLoader.item.key(event)) return true;
            return true;
        }
        if (win.view === "" && win.pillUp) return pill.key(event);
        if (win.reading) return readPill.key(event);
        return false;
    }

    // Empty space inside a surface can also reach the backdrop MouseArea.
    function backdropPress(x, y) {
        const hits = item => item.contains(item.mapFromItem(stage, x, y));
        if (win.menuOpen && (hits(menuDrop) || (win.sub !== "" && hits(subDrop)))) return;
        if ((win.view !== "" && hits(stageHit)) || (pill.enabled && hits(pill))
                || (win.reading && hits(readHit)) || (placard.opened && hits(placardHit))) {
            win.closeMenu();
            return;
        }
        win.outsidePress();
    }
    function outsidePress() {
        if (win.stageNext !== "") return;
        if (win.pinned || win.stays) { win.closeMenu(); return; }
        win.closeAll();
    }

    // ── the mask: only the surfaces take the pointer
    readonly property rect stageBox: unfoldItem.bounds
    // Each region follows an item, so it moves with it
    mask: Region {
        Region { item: win.catching ? stage : null }
        Region { item: pill.enabled ? pill : null }
        Region { item: win.menuOpen ? menuDrop : null }
        Region { item: win.sub !== "" ? subDrop : null }
        Region { item: win.view !== "" && win.stageNext === "" ? (win.handled ? stage : stageHit) : null }
        Region { item: win.reading ? readHit : null }
        Region { item: placard.opened ? placardHit : null }
    }

    Item {
        id: stage
        anchors.fill: parent
        focus: true
        readonly property real lithicScale: win.s
        Keys.onPressed: event => event.accepted = win.routeKey(event)
        // Alt+Down opens the model menu from the answer, as in the composer;
        // a shortcut, because the answer's own keys take Down first
        Shortcut {
            sequences: ["Alt+Down"]
            enabled: win.view === "window" && !win.menuOpen
            context: Qt.WindowShortcut
            onActivated: win.openMenu("model", "window")
        }
        // while a surface holds the keyboard the whole output is ours: a
        // press that reaches no surface is a press elsewhere
        MouseArea {
            anchors.fill: parent
            enabled: win.catching
            acceptedButtons: Qt.AllButtons
            onPressed: mouse => win.leaving && !win.menuOpen ? win.lend() : win.backdropPress(mouse.x, mouse.y)
        }
        HoverHandler {
            enabled: win.leaving
            onPointChanged: if (hovered) win.pointerAt(point.position.x, point.position.y)
        }

        // the pill
        SelectionPill {
            id: pill
            z: 2                                 // over a pinned window it may share the place with
            x: win.pillRect.x
            y: win.pillRect.y
            visible: win.pillUp
            enabled: win.pillUp && !win.pillLeaving && win.pillShown > 0.5
            opacity: Math.min(1, Math.max(0, win.pillT) * (Look.fluent ? 1.6 : 1.3)) * win.pillShown
            readonly property real grown: win.pillLeaving ? 0.96 + 0.04 * win.pillT : 0.92 + 0.08 * win.pillT
            transform: Scale {
                origin.x: Math.max(0, Math.min(pill.width, win.anchor.x - pill.x))
                origin.y: win.pillAt.above ? pill.height : 0
                xScale: pill.grown
                yScale: pill.grown
            }
            pins: win.pins
            language: win.language
            ring: win.ring
            open: win.menuOwner === "pill" ? (win.menu === "lang" ? "translate:list" : win.menu) : ""
            onMark: {
                win.job = null;
                win.pressed = false;
                win.closeMenu();
                win.origin = "pill";
                win.context = { screen: false, copied: false };
                win.unfold("composer", win.pillRect);
                win.takeKeys();
            }
            onPin: id => win.run(id, win.pillRect, {})
            onPinList: id => win.openMenu("lang", "pill")
            onMore: win.openMenu("more", "pill")
            onClose: win.openMenu("close", "pill")
            onHide: win.closeAll()
        }

        // the stage: one surface at a time, morphing from what opened it
        Unfold {
            id: unfoldItem
            anchors.fill: parent
            visible: win.view !== ""
            enabled: win.stageNext === ""
            opacity: win.stageOpacity
            transform: Translate {
                y: Lithic.style.look.layer ? 0 : (1 - win.stageOpacity) * Lithic.style.size.dialogExitTravel * win.s
            }
            from: win.stageFrom
            to: win.stageTo
            fromPart: win.fromPill || win.stageNext === "shrunk" || win.view === "window" && win.origin === "shrunk" ? "menu" : "dialog"
            toPart: win.view === "shrunk" ? "menu" : "dialog"
            m: win.stageM
            Loader {
                id: stageLoader
                active: win.view !== "" && win.view !== "shrunk"
                sourceComponent: win.view === "composer" ? composerC : win.view === "window" ? (win.job ? jobC : windowC) : win.view === "dict" ? dictC : null
                opacity: 1 - compact.opacity
                HoverHandler {
                    id: overJob
                    enabled: win.stays
                    onHoveredChanged: {
                        if (hovered) { win.keep(); win.lookJob(); }
                        else if (!reshaped.running) win.lend();
                        else if (!win.keysLent) win.leaving = true;
                    }
                }
            }
            WritingPill {
                id: compact
                bare: true
                lifted: false
                done: !win.writing
                enabled: win.view === "shrunk"
                visible: opacity > 0
                opacity: win.view === "shrunk" ? 1
                    : win.stageNext === "shrunk" || (win.view === "window" && win.origin === "shrunk") ? Spatial.openerShown(win.stageM) : 0
                onReopen: win.regrow()
            }
        }

        // the menu, and the list beside one of its rows
        UnfoldDown {
            id: menuDrop
            z: 3
            visible: win.menu !== ""
            readonly property Item body: menuLoader.item
            readonly property real wantH: !body ? 0
                : body.fullHeight === undefined ? body.height
                : win.menu === "more" || win.menu === "actions" ? body.fullHeight
                : Math.min(body.fullHeight, Math.round(420 * win.s))
            property rect exitTrigger
            readonly property rect trigger: {
                if (!win.menuOpen) return menuDrop.exitTrigger;
                if (win.menuOwner === "pill") {
                    return Qt.rect(win.pillRect.x, win.pillRect.y, win.pillRect.width, win.pillRect.height);
                }
                if (win.menuOwner === "composer" && win.menu === "model" && stageLoader.item && stageLoader.item.chipRect) {
                    const c = stageLoader.item.chipRect();
                    return Qt.rect(win.stageTo.x + c.x, win.stageTo.y + c.y, c.width, c.height);
                }
                if (win.menuOwner === "composer") return win.stageTo;
                if (win.menuOwner === "window" && win.menu === "lang" && stageLoader.item && stageLoader.item.langRect) {
                    const l = stageLoader.item.langRect();
                    return Qt.rect(win.winX + l.x, win.winY + l.y, l.width, l.height);
                }
                // the answer's header Model button, where AnswerWindow placed it
                if (win.menuOwner === "window" && win.menu === "model" && stageLoader.item && stageLoader.item.modelRect) {
                    const m = stageLoader.item.modelRect();
                    return Qt.rect(win.winX + m.x, win.winY + m.y, m.width, m.height);
                }
                if (win.menuOwner === "window" && stageLoader.item && stageLoader.item.regenRect) {
                    const r = stageLoader.item.regenRect();
                    return Qt.rect(win.winX + r.x, win.winY + r.y, r.width, r.height);
                }
                if (win.menuOwner === "dict") return Qt.rect(win.winX, win.winY + dictSize.height - Math.round(46 * win.s), dictSize.width, Math.round(46 * win.s));
                if (win.menuOwner === "read") return Qt.rect(readPill.x, readPill.y, readPill.width, readPill.height);
                return Qt.rect(0, 0, 0, 0);
            }
            readonly property var at: body
                ? Placement.menu(trigger, trigger.x,
                    win.menu === "close" || win.menuOwner === "window" ? trigger.x + trigger.width : null,
                    body.width, wantH, win.wide, win.tall, win.s)
                : { x: 0, y: 0, h: 0, edge: "bottom" }
            x: menuDrop.at.x
            y: menuDrop.at.y
            width: body ? body.width : 0
            height: Math.min(menuDrop.wantH, menuDrop.at.h)
            edge: menuDrop.at.edge
            r: win.menuR
            bend: win.menuBend
            Loader {
                id: menuLoader
                active: win.menu !== ""
                sourceComponent: win.menu === "more" || win.menu === "actions" ? actionMenuC
                    : win.menu === "close" ? dismissC
                    : win.menu === "regen" || win.menu === "model" ? modelC
                    : win.menu === "lang" || win.menu === "dictLang" ? langC
                    : win.menu === "voices" ? voicesC : null
            }
        }
        UnfoldDown {
            id: subDrop
            z: 3
            visible: win.sub !== ""
            readonly property Item body: subLoader.item
            readonly property real wantH: body ? Math.min(body.fullHeight, Math.round(400 * win.s)) : 0
            readonly property var at: body && menuLoader.item && menuLoader.item.rowRect
                ? Placement.side(Qt.rect(0, menuDrop.y + menuLoader.item.rowRect(win.sub).y, 0, 0),
                    Qt.rect(menuDrop.x, menuDrop.y, menuDrop.width, menuDrop.height), body.width, wantH, win.wide, win.tall, win.s)
                : { x: 0, y: 0, h: 0, edge: "right" }
            x: subDrop.at.x
            y: subDrop.at.y
            width: body ? body.width : 0
            height: Math.min(subDrop.wantH, subDrop.at.h)
            edge: subDrop.at.edge
            r: win.subR
            bend: win.subBend
            Loader {
                id: subLoader
                active: win.sub !== ""
                sourceComponent: win.sub === "translate" ? subLangC : win.sub === "@read" ? subVoiceC : subToneC
            }
        }

        // reading aloud
        ReadAloudPill {
            id: readPill
            visible: win.reading
            x: Placement.settle(win.readX, win.readY, width, height, win.wide, win.tall, win.s).x
            y: Placement.settle(win.readX, win.readY, width, height, win.wide, win.tall, win.s).y
            voiceName: String(win.helper.speak.voice || I18n.tr("Voice"))
            phase: String(win.helper.speak.state || "idle")
            sentence: Number(win.helper.speak.index || 0) + (win.helper.speak.state === "reading" ? 1 : 0)
            speed: Number(win.helper.speak.speed || 1)
            error: String(win.helper.speak.error || "")
            onPlayPause: {
                if (readPill.playing) win.helper.call("speakStop");
                else win.helper.call("speak", { text: win.selText });
            }
            onSetSpeed: speed => win.helper.call("speak", { text: win.selText, speed: speed })
            onVoices: win.openMenu("voices", "read")
            onClose: {
                win.helper.call("speakStop");
                win.reading = false;
                win.closeMenu();
                win.checkDone();
            }
            onDragBy: (dx, dy) => { win.readX = readPill.x + dx; win.readY = readPill.y + dy; }
        }

        Item {
            id: stageHit
            x: win.stageBox.x
            y: win.stageBox.y
            width: win.stageBox.width
            height: win.stageBox.height
        }
        Item {
            id: readHit
            x: readPill.x - Math.round(28 * win.s)
            y: readPill.y
            width: readPill.width + Math.round(28 * win.s)
            height: readPill.height
        }
        Item {
            id: placardHit
            x: placard.x
            y: placard.y
            width: placard.width
            height: placard.height
        }
        Placard {
            id: placard
            parent: stage
            x: win.noteAt ? win.noteAt.x : (parent.width - width) / 2
            y: win.noteAt ? win.noteAt.y : Math.max(0, parent.height - Lithic.style.size.placardBottom - height)
            onActionTriggered: {
                win.helper.call("undo");
                placard.close();
            }
            onClosed: win.checkDone()
        }
    }
    // where the note shows, taken when it opens: by the open surface, so a
    // choice made there is read there, and still while that surface goes
    property var noteAt: null
    readonly property var allowance: Job.left(win.helper.status, win.writing)
    readonly property bool lastAsk: !!win.allowance && !!win.allowance.of && (win.allowance.asks === 1 || win.allowance.asks === 0 && win.writing)
    readonly property string leftLine: {
        const left = win.allowance;
        if (!left) return "";
        if (!left.of) return I18n.tr("Ember, %1% left this month").arg(left.percent);
        if (win.writing && left.asks === 0) return I18n.tr("Your last free ask is used. This one goes as far as it reaches.");
        return left.asks === 1 ? I18n.tr("Your last free ask") : I18n.tr("%1 of %2 free asks left").arg(left.asks).arg(left.of);
    }
    // Ember cannot take a question because no free ask is left: said here, with the time
    readonly property string freeGone: {
        const status = win.helper.status;
        if (status.ready !== false || !status.asks || status.asks.left !== 0) return "";
        return win.refusal("free_asks_used");
    }
    // why Ember took no question, in the person's own language and clock; "" when it is something else
    function refusal(code) {
        switch (code) {
        case "ember-signin": return I18n.tr("Sign in to use Ember");
        case "entitlement": return I18n.tr("This needs a Ryoku Ember plan.");
        case "free_asks_paused": return I18n.tr("Free asks are used up for everyone right now.");
        case "free_asks_used": {
            const asks = win.helper.status.asks, at = asks && asks.left === 0 ? win.askTime(asks.nextAt) : "";
            return at ? I18n.tr("You have no free asks left. The next one comes back %1.").arg(at)
                : I18n.tr("You have no free asks left.");
        }
        }
        return "";
    }
    // "today at 7:00 PM", "tomorrow at 01:00" or "on 30 December at 01:00"; "" when not known
    function askTime(ms) {
        const then = new Date(Number(ms) || 0), now = new Date();
        if (!(then > now)) return "";
        const tomorrow = new Date();
        tomorrow.setDate(now.getDate() + 1);
        const time = TimeFormat.format(then);
        if (then.toDateString() === now.toDateString()) return I18n.tr("today at %1").arg(time);
        if (then.toDateString() === tomorrow.toDateString()) return I18n.tr("tomorrow at %1").arg(time);
        return I18n.tr("on %1 at %2").arg(then.toLocaleDateString(Qt.locale(I18n.lang), "d MMMM")).arg(time);
    }
    // the window that opens or grows while a note stands would come to lie under it
    onStageBoxChanged: {
        reshaped.restart();
        if (placard.visible && win.view !== "" && win.view !== "shrunk") win.noteAt = win.notePlace();
    }
    function notePlace() { return Placement.note(win.stageBox, placard.width, placard.height, win.wide, win.tall, win.s); }
    function note(text, undo, putBack) {
        if (!text) return;
        win.noteAt = win.view !== "" && win.view !== "shrunk" ? win.notePlace() : null;
        placard.message = text;
        placard.actionText = !undo ? "" : putBack ? I18n.tr("Put back") : I18n.tr("Undo");
        placard.close();
        placard.open();
        win.helper.said = "";
    }

    // ── the surfaces
    Component {
        id: composerC
        Composer {
            bare: true
            lifted: false
            quote: win.selText
            quoteSource: win.sel.source === "primary" ? win.selSource : ""
            browserQuote: win.sel.source === "browser"
            voice: String(win.helper.speak.voice || "")
            context: win.contextChips
            harness: String(win.helper.frame.harness || "")
            setup: win.helper.status.ready === false && (win.pressed || !win.standIn) ? win.freeGone || I18n.tr(String(win.helper.status.why || "")) || win.modelName : ""
            fix: String(win.helper.status.fixAction || "")
            modelName: win.modelName
            oniModel: !!win.helper.modelNow.oni
            modelLetter: win.helper.modelNow.letter || ""
            modelOpen: win.menu === "model" && win.menuOwner === "composer"
            ask: win.job
            leftLine: win.leftLine
            freeLine: win.allowance && win.allowance.of ? win.leftLine : ""
            leftWarn: win.lastAsk
            rtl: !!win.job && I18n.rtl
            Component.onCompleted: {
                const d = win.helper.drafts[win.draftKey];
                if (d) fill(d);
            }
            onApps: win.openApps()
            onSettings: win.openSettings()
            onModel: win.openMenu("model", "composer")
            onAccount: win.openAccount(String(win.helper.status.fixAction || ""))
            onSend: text => win.job ? win.askApp(text) : win.sendQuestion(text)
            onToggleContext: key => win.toggleContext(key)
            onOpenActions: win.openMenu("actions", "composer")
            onRecall: if (win.helper.lastQuestion) text = win.helper.lastQuestion
            onClose: {
                if (win.origin === "pill") win.fold("pill");
                else win.closeAll();
            }
            onDiscard: {
                if (win.origin === "pill") { win.forgetDraft(); win.fold("pill"); }
                else win.closeAll(true);
            }
        }
    }
    Component {
        id: windowC
        AnswerWindow {
            id: answer
            bare: true
            lifted: false
            width: win.winW
            height: win.winH
            title: win.turns.length ? String(win.turns[0].title || "") : win.pendingTitle
            quote: win.selText
            source: win.selSource
            turns: win.turns
            phase: win.phase
            write: win.sel.mode === "write" && win.sel.replace === true
            writeUpdateNeeded: win.sel.updateNeeded === true
            pinned: win.pinned
            modelName: win.modelName
            modelOni: !!win.helper.modelNow.oni
            modelLetter: win.helper.modelNow.letter || ""
            modelOpen: win.menu === "model" && win.menuOwner === "window"
            modelPicked: !!win.helper.frame.pick
            onSettings: win.openMenu("model", "window")
            onClose: win.closeAll()
            onPinToggle: win.pinned = !win.pinned
            onStop: {
                win.helper.call("cancel");
                answer.stopGuard = true;
                guard.restart();
            }
            onRegenerate: {
                win.expect("regen", "");
                win.helper.call("regenerate", {}, win.settleCall);
            }
            onRegenerateMenu: win.openMenu("regen", "window")
            onLanguageMenu: win.openMenu("lang", "window")
            onGo: index => win.helper.call("page", { index: index })
            onPrimary: win.closeAfter(answer.write ? "replace" : "copy")
            onInsert: win.closeAfter("insert")
            onCopyText: text => win.helper.call("copy", { text: text, quiet: true })
            onSpeak: {
                win.readX = win.winX;
                win.readY = win.winY + win.winH + Math.round(8 * win.s);
                win.reading = true;
                win.helper.call("speak", {});
            }
            onFollowup: (text, edit) => {
                answer.follow.text = "";
                win.expect(edit ? "edit" : "follow", text);
                // a refused call hands the typed question back to the field
                win.helper.call("followup", edit ? { prompt: text, edit: true } : { prompt: text }, (ok, value, error) => {
                    win.settleCall(ok, value, error);
                    if (ok || answer.follow.text !== "") return;
                    if (edit) answer.startEdit(text);
                    else answer.follow.text = text;
                });
            }
            onLink: url => Qt.openUrlExternally(url)
            onDragBy: (dx, dy) => {
                win.handled = true;
                win.winX += dx;
                win.winY += dy;
            }
            onDragDone: {
                win.handled = false;
                const at = Placement.settle(win.winX, win.winY, win.winW, win.winH, win.wide, win.tall, win.s);
                win.ease("winX", at.x);
                win.ease("winY", at.y);
            }
            onResizeBy: (dx, dy) => {
                win.handled = true;
                win.winW = Math.max(Math.round(400 * win.s), Math.min(win.wide - win.winX - win.m, win.winW + dx));
                // a window fitted under the least size stays put until it is pulled longer
                win.winH = Math.max(Math.min(Math.round(300 * win.s), win.winH), Math.min(win.tall - win.winY - win.m, win.winH + dy));
            }
            onResizeDone: {
                win.handled = false;
                win.helper.remember(win.winW, Math.max(Math.round(300 * win.s), win.winH));
            }
            // as tall as the thread: down to the edge of the screen, and no
            // higher up than the least size needs
            onFitTo: h => win.winH = Math.max(Math.min(Math.round(300 * win.s), h), Math.min(win.tall - win.winY - win.m, h))
            Timer {
                id: guard
                interval: 1000
                onTriggered: answer.stopGuard = false
            }
        }
    }
    Component {
        id: jobC
        JobWindow {
            id: jobView
            bare: true
            lifted: false
            width: win.winW
            height: win.winH
            ask: win.job
            page: win.shown
            pending: win.pending
            noted: win.helper.pages.slice(0, win.helper.pageIndex).some(p => p.show && p.show.note)
            question: win.pending && win.pendingTurn && win.pendingTurn.prompt ? win.pendingTurn.prompt
                : String(win.helper.page && (win.helper.page.prompt || win.helper.page.title) || win.pendingTitle)
            leftLine: win.leftLine
            leftWarn: win.lastAsk
            rtl: I18n.rtl
            ring: win.ring
            away: win.keysLent
            maxHeight: win.tall - 2 * win.m
            // a plan the app draws itself needs only its two buttons
            readonly property bool small: !!(plan && plan.drawn)
            function fit() {
                const w = Math.min(win.wide - 2 * win.m, Math.round((small ? 380 : 440) * win.s));
                win.winX = Placement.hold(win.winX, win.winW, w, win.anchor, win.wide, win.s);
                win.winW = w;
                win.fitJob(wanted);
            }
            onSmallChanged: fit()
            onWantedChanged: win.fitJob(wanted)
            Component.onCompleted: fit()
            onClose: win.closeAll()
            onStop: win.helper.call("cancel")
            onDecide: (plan, yes) => win.helper.call("decide", { plan: plan, yes: yes }, (ok, value, error) => {
                if (ok) return;
                jobView.answered = "";
                if (error) win.note(String(error), false);
            })
            onUndo: plan => win.helper.call("undoPlan", { plan: plan })
            onOpen: target => win.helper.call("openShown", { target: target })
            onFollowup: text => {
                jobView.follow.text = "";
                win.expect("follow", text);
                win.helper.call("followup", { prompt: text }, (ok, value, error) => {
                    win.settleCall(ok, value, error);
                    if (!ok && jobView.follow.text === "") jobView.follow.text = text;
                });
            }
            onRetry: {
                win.expect("regen", "");
                win.helper.call("regenerate", {}, win.settleCall);
            }
            onModel: win.openMenu("model", "window")
            refusal: jobView.stage === "error" ? win.refusal(jobView.code) : ""
            onApps: win.openApps()
            onAccount: action => win.openAccount(action)
            onDragBy: (dx, dy) => {
                win.handled = true;
                win.winX += dx;
                win.winY += dy;
            }
            onDragDone: {
                win.handled = false;
                const at = Placement.settle(win.winX, win.winY, win.winW, win.winH, win.wide, win.tall, win.s);
                win.ease("winX", at.x);
                win.ease("winY", at.y);
            }
        }
    }
    Component {
        id: dictC
        DictionaryCard {
            id: card
            height: win.winH
            bare: true
            lifted: false
            word: win.selText.trim()
            target: win.language
            text: win.shown ? String(win.shown.text || "") : ""
            writing: win.writing
            ring: win.ring
            onClose: win.closeAll()
            onSpeakWord: win.speakText(win.selText)
            onCopyTranslation: text => {
                win.helper.call("copy", { text: text });
                card.copied = true;
                copiedFor.restart();
            }
            onChangeLanguage: win.openMenu("dictLang", "dict")
            onExplain: win.run("explain", win.stageTo, {})
            Timer {
                id: copiedFor
                interval: 1200
                onTriggered: card.copied = false
            }
        }
    }
    Component {
        id: actionMenuC
        ActionMenu {
            bare: true
            lifted: false
            rows: win.menuRows
            pinCount: win.pinIds.length
            ring: win.ring
            cursor: win.ring ? (win.menuRows.length ? win.menuRows[0].key : "") : ""
            expanded: win.sub
            modelName: win.modelName
            modelOni: !!win.helper.modelNow.oni
            modelLetter: win.helper.modelNow.letter || ""
            foot: win.menuOwner === "pill"
            maxHeight: menuDrop.at.h
            onRun: key => win.menuRow(key)
            onOpenList: key => win.openSub(key)
            onCloseList: win.closeSub(false)
            onPin: key => win.pinToggle(key)
            onChip: win.openMenu("model", win.menuOwner)
        }
    }
    Component {
        id: dismissC
        DismissMenu {
            bare: true
            lifted: false
            site: String(win.sel.host || "")
            app: String(win.sel.app || "")
            ring: win.ring
            onPick: scope => win.closeAfter("disable", { scope: scope })
        }
    }
    Component {
        id: modelC
        ModelList {
            bare: true
            lifted: false
            groups: {
                const g = win.helper.modelGroups.slice();
                if (win.menu === "regen" && win.shown && win.shown.action === "ask")
                    g.push({ title: "", rows: [{ id: "@save", name: I18n.tr("Save as action"), note: "", oni: true }] });
                return g;
            }
            footer: ({ id: "@settings", name: I18n.tr("Oni Helper settings…"), note: I18n.tr("Opens Ryoni") })
            cursor: win.helper.model
            ring: win.ring
            maxHeight: menuDrop.at.h
            onPick: id => win.pickModel(id)
            onAct: action => win.openAccount(action)
        }
    }
    Component {
        id: langC
        SubList {
            bare: true
            lifted: false
            kind: "language"
            recent: win.helper.languages
            chosen: win.language
            ring: win.ring
            maxHeight: menuDrop.at.h
            onPick: id => win.pickLanguage(id)
        }
    }
    Component {
        id: voicesC
        SubList {
            bare: true
            lifted: false
            kind: "plain"
            items: win.voices
            chosen: String(win.helper.speak.voice || "")
            maxHeight: menuDrop.at.h
            onPick: id => {
                win.closeMenu();
                win.helper.call("speak", { text: win.selText, voice: id });
            }
        }
    }
    Component {
        id: subLangC
        SubList {
            bare: true
            lifted: false
            kind: "language"
            recent: win.helper.languages
            chosen: win.language
            maxHeight: subDrop.at.h
            onPick: id => win.pickLanguage(id)
        }
    }
    Component {
        id: subToneC
        SubList {
            bare: true
            lifted: false
            kind: "plain"
            items: ["professional", "casual", "friendly", "confident", "direct"].map(t => ({ id: t, name: win.toneTitle(t) }))
            chosen: win.helper.tone
            maxHeight: subDrop.at.h
            onPick: id => win.pickTone(id)
        }
    }
    Component {
        id: subVoiceC
        SubList {
            bare: true
            lifted: false
            kind: "plain"
            items: win.voices
            chosen: String(win.helper.speak.voice || "")
            maxHeight: subDrop.at.h
            onPick: id => {
                win.closeMenu();
                win.hidePill();
                win.view = "";
                win.readX = win.pillAt.x;
                win.readY = win.pillAt.y;
                win.reading = true;
                win.helper.call("speak", { text: win.selText, voice: id });
            }
        }
    }
    // the voices, asked for when a voice list first opens
    property var voices: []
    onSubChanged: if (win.sub === "@read") win.loadVoices()
    onMenuChanged: if (win.menu === "voices") win.loadVoices()
    function loadVoices() {
        win.helper.call("voices", {}, (ok, value) => {
            if (!ok || !value) return;
            const list = value.voices || [];
            win.voices = list.filter(v => v.installed !== false).map(v => ({ id: String(v.id), name: String(v.name || v.id), native: String(v.language || "") }));
        });
    }
}
