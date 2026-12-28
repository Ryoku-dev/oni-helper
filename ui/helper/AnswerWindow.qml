pragma ComponentBehavior: Bound

import QtQuick
import Lithic
import Ryoku.Ui.Singletons
import "look"
import "thread.js" as Thread

// The floating answer. It grows out of the composer (or the menu row, or the
// pill) and holds one thread: Oni's mark and the subject over it, the quote
// it answers, then each turn (the question, the answer, who wrote it), and at
// its foot a deck a step off the page: what to do with the answer and the
// next question. The header drags; the corner resizes (the host remembers the
// size, never the place); pin keeps it open on clicks elsewhere.
Bubble {
    id: root
    part: "dialog"
    property string title: ""
    property string quote: ""
    property string source: ""
    property bool quoteOpen: false
    // [Thread.turns rows]: the last one is the one the deck and the keys act on
    property var turns: []
    property string phase: "writing"      // the last turn: writing | done | error | cancelled
    property bool write: false            // Replace and Insert can write back
    property bool writeUpdateNeeded: false
    readonly property string writeUpdateHelp: I18n.tr("Update the Ryoku browser extension to write here.")
    property bool pinned: false
    property string modelName: ""
    property bool modelOni: true
    property string modelLetter: ""
    property bool modelOpen: false
    property bool modelPicked: false      // the next question stays with a model picked for this talk
    property bool ring: false
    property string cursor: ""
    property bool editing: false
    property bool stopGuard: false        // set by the host for 1 s after Esc stopped a run
    property alias follow: followUp
    readonly property bool writing: root.phase === "writing"
    readonly property bool failed: root.phase === "error"
    // where the thread is scrolled, for the smoke test
    // empty: room left under a thread that fits; top: where the newest turn starts in view
    readonly property var scroll: ({ y: body.contentY, end: body.end, empty: Math.max(0, body.height - body.contentHeight),
        top: root.lastItem() ? root.lastItem().y - body.contentY : 0 })
    readonly property var lastTurn: root.turns.length ? root.turns[root.turns.length - 1] : ({})
    // a translation's first answer can be asked again in another language
    readonly property string language: root.turns.length === 1 && root.lastTurn.action === "translate" ? String(root.lastTurn.language || "") : ""
    readonly property bool hasAnswer: !root.writing && !root.failed && String(root.lastTurn.text || "") !== ""
    signal close()
    signal settings()
    signal pinToggle()
    signal stop()
    onStop: followUp.waiting = false
    signal regenerate()
    signal regenerateMenu()
    signal languageMenu()
    signal go(int page)
    signal primary()
    signal insert()
    signal copyText(string text)
    signal speak()
    signal followup(string text, bool edit)
    signal link(string url)
    signal dragBy(real dx, real dy)
    signal dragDone()
    signal resizeBy(real dx, real dy)
    signal resizeDone()
    signal fitTo(real height)

    readonly property real pad: Math.round(20 * root.s)
    readonly property real headH: Math.round(62 * root.s)
    readonly property real deckGap: Math.round(10 * root.s)
    readonly property real bodyTop: (quoteBlock.visible ? quoteBlock.y + quoteBlock.height : root.headH) + Math.round(12 * root.s)
    width: Math.round(504 * root.s)
    height: Math.round(400 * root.s)

    readonly property var order: {
        const out = root.language !== "" ? ["lang", "settings", "pin", "close"] : ["settings", "pin", "close"];
        if (quoteBlock.visible) out.push("quote");
        if (root.writing) {
            out.push("regen");
        } else {
            if (root.write && String(root.lastTurn.text || "") !== "") out.push("acopy");
            if (Number(root.lastTurn.alts || 1) > 1) out.push("prev", "next");
            if (String(root.lastTurn.prompt || "") !== "") out.push("edit");
            if (root.failed) out.push("regen", "choose");
            else out.push("regen", "regen:menu");
            out.push("primary");
            if (root.write) out.push("insert");
            out.push("speak");
        }
        out.push("@follow");
        if (followUp.hasText || followUp.stops) out.push("@send");
        return out;
    }
    function lit(key) { return root.ring && root.cursor === key; }
    function setCursor(key) {
        root.cursor = key;
        if (key === "@follow") followUp.input.forceActiveFocus();
        else keys.forceActiveFocus();
    }
    function step(by) {
        const list = root.order;
        let i = list.indexOf(root.cursor);
        i = i < 0 ? (by > 0 ? 0 : list.length - 1) : (i + by + list.length) % list.length;
        root.ring = true;
        root.setCursor(list[i]);
    }
    // Copy says "Copied" for a moment before the window goes. The text is on
    // the clipboard at once, so closing early loses nothing. Replace and
    // reduced motion close at once.
    property bool copiedNote: false
    function primaryAction() {
        if (root.copiedNote || !root.hasAnswer) return;
        if (root.write || Look.still) { root.primary(); return; }
        root.copyText(String(root.lastTurn.text || ""));
        root.copiedNote = true;
        copiedHold.restart();
    }
    Timer { id: copiedHold; interval: 600; onTriggered: root.primary() }
    property int seen: 0
    readonly property int alt: Number(root.lastTurn.alt || 0)
    // Fit the height to the thread, however short, up to 70% of the screen. It
    // never goes through resizeDone, so the size the person chose stays what the
    // next window opens at.
    readonly property real chrome: root.bodyTop + Math.round(10 * root.s) + deck.height + root.deckGap
    // the height is the thread's own until the person drags the corner
    property bool fitted: false
    function fitHeight() {
        const screen = root.Window.window ? root.Window.window.height : 0;
        const want = Thread.fit(body.contentHeight, root.chrome, 0, screen > 0 ? Math.round(0.7 * screen) : root.height);
        root.fitted = true;
        if (Math.abs(want - root.height) < 1) return;
        root.fitTo(want);
        root.dragDone();
    }
    // a longer question or an opened quote must not squeeze a short answer away
    onChromeChanged: if (root.fitted && !root.writing) refit.restart()
    Timer { id: refit; interval: 0; onTriggered: root.fitHeight() }
    function lastItem() { return turnList.count ? turnList.itemAt(turnList.count - 1) : null; }
    // the last turn's pages, by the pager's place
    function goAlt(by) {
        const t = root.lastTurn;
        const list = t.pages || [];
        const i = Number(t.alt || 0) + by;
        if (!root.writing && i >= 0 && i < list.length) root.go(list[i]);
    }
    // Regenerate's ▾, in the window's coordinates, for the list it opens
    function regenRect() {
        const it = root.lastItem();
        if (!it || !it.split || !it.split.visible) return Qt.rect(0, root.height - Math.round(110 * root.s), root.width - root.pad, Math.round(30 * root.s));
        const p = it.split.mapToItem(root, 0, 0);
        return Qt.rect(p.x, p.y, it.split.width, it.split.height);
    }
    // the header's Model button, in the window's coordinates, for the model menu
    function modelRect() {
        const p = modelButton.mapToItem(root, 0, 0);
        return Qt.rect(p.x, p.y, modelButton.width, modelButton.height);
    }
    // the header's language chip, for the language list
    function langRect() {
        const p = langChip.mapToItem(root, 0, 0);
        return Qt.rect(p.x, p.y, langChip.width, langChip.height);
    }
    function startEdit(prompt) {
        root.editing = true;
        followUp.text = prompt;
        root.ring = false;
        root.cursor = "@follow";
        followUp.input.forceActiveFocus();
        followUp.input.cursorPosition = followUp.text.length;
    }
    function stopEdit() {
        root.editing = false;
        followUp.text = "";
    }
    function activate(key) {
        switch (key) {
        case "lang": root.languageMenu(); break;
        case "settings": root.settings(); break;
        case "pin": root.pinToggle(); break;
        case "close": root.close(); break;
        case "quote": root.quoteOpen = !root.quoteOpen; break;
        case "acopy": { const it = root.lastItem(); if (it) it.copyNow(); break; }
        case "prev": root.goAlt(-1); break;
        case "next": root.goAlt(1); break;
        case "edit": root.startEdit(String(root.lastTurn.prompt || "")); break;
        case "regen": if (root.writing) root.stop(); else root.regenerate(); break;
        case "regen:menu": root.regenerateMenu(); break;
        case "choose": root.settings(); break;
        case "primary": root.primaryAction(); break;
        case "insert": root.insert(); break;
        case "speak": root.speak(); break;
        case "@send": followUp.submit(); break;
        case "@follow": followUp.input.forceActiveFocus(); break;
        }
    }
    // the window's keys; true when one was taken
    function key(event) {
        const k = event.key;
        const ctrl = (event.modifiers & Qt.ControlModifier) !== 0;
        const shift = (event.modifiers & Qt.ShiftModifier) !== 0;
        const alt = (event.modifiers & Qt.AltModifier) !== 0;
        if (k === Qt.Key_Escape) {
            if (root.editing) root.stopEdit();
            else if (root.writing) root.stop();
            else if (!root.stopGuard) root.close();
            return true;
        }
        if (k === Qt.Key_Tab) { root.step(1); return true; }
        if (k === Qt.Key_Backtab) { root.step(-1); return true; }
        if (ctrl && (k === Qt.Key_Return || k === Qt.Key_Enter)) {
            // The retired Ctrl+Shift+Enter handoff must never insert into a field.
            if (!shift && !alt && root.write && !root.writing) root.insert();
            return true;
        }
        if (ctrl && shift && k === Qt.Key_P) { root.pinToggle(); return true; }
        if (ctrl && k === Qt.Key_R) { if (!root.writing) root.regenerate(); return true; }
        if (ctrl && k === Qt.Key_E) { if (!root.writing && String(root.lastTurn.prompt || "") !== "") root.startEdit(String(root.lastTurn.prompt)); return true; }
        if (ctrl && k === Qt.Key_L || (!ctrl && !alt && k === Qt.Key_Slash)) { root.ring = event.text.length > 0 || ctrl; root.setCursor("@follow"); return true; }
        if (ctrl && k === Qt.Key_C) { const it = root.lastItem(); if (it && !root.writing) it.copyNow(); return true; }
        if (alt && k === Qt.Key_Left) { root.goAlt(-1); return true; }
        if (alt && k === Qt.Key_Right) { root.goAlt(1); return true; }
        if (k === Qt.Key_Return || k === Qt.Key_Enter || k === Qt.Key_Space) {
            if (root.cursor !== "" && root.ring) root.activate(root.cursor);
            else if (root.hasAnswer && k !== Qt.Key_Space) root.primaryAction();
            else if (root.failed && k !== Qt.Key_Space) root.regenerate();
            return true;
        }
        // Start typing anywhere on an answer. Leave shortcuts, navigation
        // and input-method events to Qt and keep the first typed character.
        if (!followUp.input.activeFocus && !(event.modifiers & Qt.MetaModifier) && !alt) {
            const paste = ctrl && k === Qt.Key_V;
            if (paste || (!ctrl && event.text && event.text.charCodeAt(0) >= 32 && k !== Qt.Key_Delete)) {
                root.ring = false;
                root.setCursor("@follow");
                if (paste) followUp.input.paste();
                else followUp.input.insert(followUp.input.cursorPosition, event.text);
                return true;
            }
        }
        if (k === Qt.Key_Down || k === Qt.Key_PageDown) { body.flick(k === Qt.Key_Down ? 40 : body.height * 0.9); return true; }
        if (k === Qt.Key_Up || k === Qt.Key_PageUp) { body.flick(k === Qt.Key_Up ? -40 : -body.height * 0.9); return true; }
        return false;
    }
    // while it writes it holds Stop; on done the primary, on a failure Retry
    onWritingChanged: if (root.cursor === "" || root.cursor === "regen" || root.cursor === "primary") root.cursor = root.writing || root.failed ? "regen" : "primary"

    // holds the keyboard when no field does; its keys rise to the window's
    Item { id: keys }
    Keys.onPressed: event => event.accepted = root.key(event)

    // header: Oni's mark and the subject; the drag handle
    Item {
        id: head
        width: parent.width
        height: root.headH
        MouseArea {
            anchors.fill: parent
            property point from
            cursorShape: pressed ? Qt.SizeAllCursor : Qt.ArrowCursor
            onPressed: mouse => from = mapToGlobal(mouse.x, mouse.y)
            onPositionChanged: mouse => {
                if (!pressed) return;
                const g = mapToGlobal(mouse.x, mouse.y);
                root.dragBy(g.x - from.x, g.y - from.y);
                from = g;
            }
            onReleased: root.dragDone()
        }
        OniBadge {
            id: badge
            x: root.pad
            anchors.verticalCenter: parent.verticalCenter
            box: 30
        }
        // "Translate to [Italian ▾]": the title's language is the chip that
        // changes it, so a narrow window never cuts the language off
        Text2 {
            id: headTitle
            readonly property string full: root.title.split("\n").map(line => line.replace(/\s+/g, " ").trim()).find(line => line !== "") || ""
            readonly property bool chipped: root.language !== "" && full.endsWith(" " + root.language)
            x: badge.x + badge.width + Math.round(11 * root.s)
            anchors.verticalCenter: parent.verticalCenter
            width: Math.min(implicitWidth, headButtons.x - x - Math.round(10 * root.s) - (langChip.visible ? langChip.width + Math.round(4 * root.s) : 0))
            text: headTitle.chipped ? headTitle.full.slice(0, -root.language.length).trim() : headTitle.full
            px: 16
            w: Font.DemiBold
            Accessible.role: Accessible.Heading
            Accessible.name: headTitle.full
        }
        Chip {
            id: langChip
            x: headTitle.x + headTitle.width + Math.round(4 * root.s)
            anchors.verticalCenter: parent.verticalCenter
            visible: root.language !== ""
            text: root.language
            trailing: "expand_more"
            h: 30
            px: 12
            maxTextWidth: Math.round(110 * root.s)
            lit: root.lit("lang")
            focusShown: lit
            Accessible.name: I18n.tr("Language · %1").arg(root.language)
            onClicked: root.languageMenu()
        }
        Row {
            id: headButtons
            anchors.right: parent.right
            anchors.rightMargin: Math.round(10 * root.s)
            anchors.verticalCenter: parent.verticalCenter
            spacing: Math.round(2 * root.s)
            // which model answers, by name: the composer's chip, one click to change
            ModelChip {
                id: modelButton
                anchors.verticalCenter: parent.verticalCenter
                name: root.modelName
                oni: root.modelOni
                letter: root.modelLetter
                open: root.modelOpen
                h: 30
                room: 120
                lit: root.lit("settings")
                focusShown: lit
                onClicked: root.settings()
            }
            IconButton {
                id: pinButton
                box: 30
                glyph: "keep"
                glyphSize: 17
                label: root.pinned ? I18n.tr("Unpin") : I18n.tr("Pin: keep it open")
                chosen: root.pinned
                plate: false
                bounce: true
                inkOverride: root.pinned ? Look.pinInk : (hovered ? Lithic.fg : Lithic.fg3)
                lit: root.lit("pin")
                focusShown: root.lit("pin")
                onClicked: root.pinToggle()
                onHoveredChanged: root.headHover("pin", hovered)
            }
            IconButton {
                id: closeButton
                box: 30
                glyph: "close"
                glyphSize: 18
                label: I18n.tr("Close")
                lit: root.lit("close")
                focusShown: root.lit("close")
                onClicked: root.close()
                onHoveredChanged: root.headHover("close", hovered)
            }
        }
    }
    // a header button's name shows under it after a short rest
    property string headTip: ""
    property string headShown: ""
    function headHover(key, on) {
        if (on) {
            root.headTip = key;
            root.headShown = "";
            headWait.restart();
        } else if (root.headTip === key) {
            root.headTip = "";
            root.headShown = "";
            headWait.stop();
        }
    }
    Timer { id: headWait; interval: Look.tipDelay; onTriggered: root.headShown = root.headTip }
    Tip {
        id: headTip
        z: 5
        visible: root.headShown !== ""
        readonly property Item at: root.headShown === "pin" ? pinButton : closeButton
        text: at.label
        x: Math.max(Math.round(8 * root.s), Math.min(root.width - width - Math.round(8 * root.s),
            headButtons.x + at.x + (at.width - width) / 2))
        y: headButtons.y + headButtons.height + Math.round(2 * root.s)
    }
    QuoteBlock {
        id: quoteBlock
        visible: root.quote.length > 0
        x: root.pad
        y: root.headH
        width: parent.width - 2 * root.pad
        text: root.quote
        source: root.source
        expanded: root.quoteOpen
        focusShown: root.lit("quote")
        onToggled: root.quoteOpen = !root.quoteOpen
    }
    // the thread
    Flickable {
        id: body
        x: root.pad
        y: root.bodyTop
        width: parent.width - 2 * root.pad + Math.round(8 * root.s)
        height: Math.max(0, deck.y - y - Math.round(10 * root.s))
        contentWidth: width
        contentHeight: bodyCol.height
        clip: true
        // Shape items ignore a scissor clip: a thread taller than the window
        // draws through a layer, so a code block or table scrolled away stays
        // inside; the layer lays the plane's own tone first (it is never left
        // uncleared, and the plane under it is that one flat tone)
        layer.enabled: body.contentHeight > body.height + 1
        boundsBehavior: Flickable.StopAtBounds
        Rectangle {
            parent: body
            anchors.fill: parent
            z: -1
            visible: body.layer.enabled
            // never fully opaque: an opaque rectangle alone in a layer is skipped
            color: Lithic.alpha(Look.bubble, 0.995)
        }
        // while it writes the answer follows its tail, until the reader scrolls
        // up; coming back to the end follows again. A finished answer is read
        // from its top, so it settles at the start of the newest turn.
        property bool following: root.writing
        function settle() {
            const it = root.lastItem();
            following = false;
            contentY = it ? Math.min(end, it.y) : 0;
        }
        readonly property real end: Math.max(0, contentHeight - height)
        function flick(by) {
            contentY = Math.max(0, Math.min(end, contentY + by));
            following = contentY >= end - 1;
        }
        onMovementEnded: following = contentY >= end - 1
        onEndChanged: if (following) contentY = end
        property bool ready: false
        Component.onCompleted: {
            ready = true;
            root.seen = root.turns.length;
            if (!root.writing) fitSoon.restart();
        }
        // after the thread has laid out; a timer dies with the window
        Timer { id: settleSoon; interval: 0; onTriggered: body.settle() }
        // A finished thread sizes the window to itself, then shows its newest turn
        Timer {
            id: fitSoon
            interval: 0
            onTriggered: {
                body.fitting = true;
                fitWindow.restart();
                root.fitHeight();
                settleSoon.restart();
            }
        }
        // the thread lays out a moment after it arrives: refit while it does
        property bool fitting: false
        Timer { id: fitWindow; interval: 400; onTriggered: body.fitting = false }
        onContentHeightChanged: if (fitting && !root.writing) fitSoon.restart()
        Connections {
            target: root
            function onWritingChanged() {
                if (root.writing) {
                    body.following = true;
                    // a window fitted to a short answer opens up again to be written in
                    if (root.height < Math.round(300 * root.s)) root.fitTo(Math.round(300 * root.s));
                    root.dragDone();
                } else fitSoon.restart();
            }
            // another answer to the same question, by the pager
            function onAltChanged() { if (root.fitted && !root.writing) fitSoon.restart(); }
            // a reply that was not streamed, or an error and its Retry, add a turn
            // without a writing phase: bring the newest turn into view
            function onTurnsChanged() {
                const n = root.turns.length;
                const grew = n > root.seen;
                root.seen = n;
                if (grew && !root.writing && body.ready) fitSoon.restart();
            }
        }
        WheelHandler {
            acceptedDevices: PointerDevice.Mouse | PointerDevice.TouchPad
            onWheel: event => body.flick(-event.angleDelta.y / 2)
        }
        Column {
            id: bodyCol
            width: body.width - Math.round(8 * root.s)
            spacing: Math.round(18 * root.s)
            // an integer model: a streamed delta updates the turns in place
            Repeater {
                id: turnList
                model: root.turns.length
                delegate: Turn {
                    required property int index
                    width: bodyCol.width
                    turn: index < root.turns.length ? root.turns[index] : ({})
                    question: root.turns.length > 1
                    showCopy: root.write || index < root.turns.length - 1
                    ring: root.ring
                    cursor: root.cursor
                    onCopyAnswer: text => root.copyText(text)
                    onCopyCode: text => root.copyText(text)
                    onRegenerate: root.regenerate()
                    onRegenerateMenu: root.regenerateMenu()
                    onModel: root.settings()
                    onStop: root.stop()
                    onEdit: prompt => root.startEdit(prompt)
                    onGo: page => root.go(page)
                    onLink: url => root.link(url)
                }
            }
        }
    }
    // scroll cue: a thin thumb and a fade where the thread goes on
    // clear of the thread's right edge, where the Retry chevron sits
    readonly property real cueGap: cue.x - (body.x + bodyCol.width)
    Shape {
        id: cue
        visible: body.contentHeight > body.height + 1
        x: root.width - Math.round(9 * root.s)
        y: body.y + body.visibleArea.yPosition * body.height
        width: Math.round(3 * root.s)
        height: body.visibleArea.heightRatio * body.height
        part: "thumb"
        fill: Lithic.paint("thumb")
    }
    Rectangle {
        visible: body.contentY > 1
        x: body.x
        y: body.y
        width: body.width - Math.round(8 * root.s)
        height: Math.round(22 * root.s)
        gradient: Gradient {
            GradientStop { position: 0; color: Look.bubble }
            GradientStop { position: 1; color: Lithic.alpha(Look.bubble, 0) }
        }
    }
    Rectangle {
        visible: body.contentY < body.end - 1
        x: body.x
        y: body.y + body.height - height
        width: body.width - Math.round(8 * root.s)
        height: Math.round(26 * root.s)
        gradient: Gradient {
            GradientStop { position: 0; color: Lithic.alpha(Look.bubble, 0) }
            GradientStop { position: 1; color: Look.bubble }
        }
    }
    // the deck: what to do with the answer, and the next question
    Item {
        id: deck
        x: root.deckGap
        width: parent.width - 2 * root.deckGap
        height: deckCol.implicitHeight + Math.round(20 * root.s)
        y: parent.height - height - root.deckGap
        Column {
            id: deckCol
            x: Math.round(10 * root.s)
            y: Math.round(10 * root.s)
            width: parent.width - Math.round(20 * root.s)
            spacing: Math.round(10 * root.s)
            Item {
                width: parent.width
                height: Math.round(34 * root.s)
                Row {
                    anchors.verticalCenter: parent.verticalCenter
                    spacing: Math.round(6 * root.s)
                    // the one solid action of the window: it keeps its place while it
                    // writes and turns accent on done, a colour change only, so
                    // nothing jumps
                    Chip {
                        text: root.write ? I18n.tr("Replace") : root.copiedNote ? I18n.tr("Copied") : I18n.tr("Copy")
                        glyph: root.write ? "" : root.copiedNote ? "check" : "content_copy"
                        keyHint: "Enter"
                        tier: root.hasAnswer ? "accent" : "quiet"
                        enabled: root.hasAnswer
                        lit: root.lit("primary")
                        focusShown: root.lit("primary")
                        onClicked: root.primaryAction()
                    }
                    Chip {
                        visible: root.hasAnswer && root.writeUpdateNeeded
                        text: I18n.tr("Replace")
                        tier: "line"
                        enabled: false
                        Accessible.description: root.writeUpdateHelp
                    }
                    Chip {
                        visible: root.write || (root.hasAnswer && root.writeUpdateNeeded)
                        text: I18n.tr("Insert below")
                        tier: "quiet"
                        enabled: root.write && root.hasAnswer
                        Accessible.description: root.writeUpdateNeeded ? root.writeUpdateHelp : ""
                        lit: root.lit("insert")
                        focusShown: root.lit("insert")
                        onClicked: if (root.write) root.insert()
                    }
                    IconButton {
                        glyph: "volume_up"
                        glyphSize: 18
                        label: I18n.tr("Read aloud")
                        enabled: root.hasAnswer
                        lit: root.lit("speak")
                        focusShown: root.lit("speak")
                        onClicked: root.speak()
                    }
                }
            }
            Text2 {
                visible: root.hasAnswer && root.writeUpdateNeeded
                width: parent.width
                wrapMode: Text.WordWrap
                text: root.writeUpdateHelp
                color: Lithic.fg3
            }
            FollowUp {
                id: followUp
                placeholder: root.modelPicked ? I18n.tr("Ask %1").arg(root.modelName) : I18n.tr("Ask a follow-up")
                width: parent.width
                writing: root.writing
                failed: root.phase !== "done"
                editing: root.editing
                ring: root.ring
                cursor: root.cursor
                onSend: text => {
                    const edit = root.editing;
                    root.editing = false;
                    root.followup(text, edit);
                }
                onStop: root.stop()
                onCancelEdit: root.stopEdit()
            }
        }
    }
    ResizeGrip {
        anchors.right: parent.right
        anchors.bottom: parent.bottom
        anchors.margins: Math.round((Look.lithic ? 2 : 3) * root.s)
        onMoved: (dx, dy) => { root.fitted = false; root.resizeBy(dx, dy); }
        onReleased: root.resizeDone()
    }
}
