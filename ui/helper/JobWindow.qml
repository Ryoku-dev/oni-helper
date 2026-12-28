pragma ComponentBehavior: Bound

import QtQuick
import Quickshell
import Lithic
import Ryoku.Ui.Singletons
import "look"
import "answer.js" as Answer
import "job.js" as Job

// A job asked of an app. Not a chat: the question, what would change, one of
// two buttons, then what happened. The window is as tall as what it holds, and
// scrolls when the screen is too short for that.
Bubble {
    id: root
    part: "dialog"
    property var ask: ({})
    property var page: null
    property bool pending: false
    property string question: ""
    property string leftLine: ""
    property bool leftWarn: false
    property bool rtl: false
    property bool ring: false
    property real maxHeight: 100000
    property string cursor: ""
    readonly property string stage: Job.stage(root.page, root.pending)
    readonly property var plan: !root.pending && root.page && root.page.plan || null
    readonly property var show: !root.pending && root.page && root.page.show || null
    // the app's word about the model stands once in a bubble, not under every answer
    property bool noted: false
    readonly property var shownItems: root.show && root.show.items || []
    readonly property string words: !root.pending && root.page ? String(root.page.text || "") : ""
    readonly property string code: root.page ? String(root.page.code || "") : ""
    readonly property bool needsApp: root.stage === "error" && (root.code === "app-old" || root.code === "no-ryoni")
    readonly property bool needsSignIn: root.stage === "error" && root.code === "ember-signin"
    // asking again gives the same answer
    readonly property bool needsPlan: root.stage === "error" && ["free_asks_used", "free_asks_paused", "entitlement"].includes(root.code)
    // why Ember took no question, in the window's own words
    property string refusal: ""
    readonly property bool finished: root.stage === "done" || root.stage === "failed" || root.stage === "undone"
    readonly property bool follows: root.finished || root.stage === "answer"
    readonly property bool canUndo: root.finished && !!(root.page && root.page.undo)
    readonly property var progress: root.stage === "working" && root.page.progress || null
    property alias follow: followUp
    property alias rows: planRows
    // the keyboard is in the app underneath
    property bool away: false
    // the plan already answered, so its buttons are not pressed twice
    property string answered: ""
    signal close()
    signal stop()
    signal decide(string plan, bool yes)
    signal undo(string plan)
    signal open(string target)
    signal followup(string text)
    signal retry()
    signal model()
    signal apps()
    signal account(string action)
    signal dragBy(real dx, real dy)
    signal dragDone()

    LayoutMirroring.enabled: root.rtl
    LayoutMirroring.childrenInherit: true

    readonly property real pad: Math.round(20 * root.s)
    readonly property real wanted: Math.round(head.height + col.height + foot.height + Math.round(8 * root.s))
    width: Math.round(440 * root.s)
    height: Math.min(root.wanted, root.maxHeight)
    // a small screen with large text: what is only said beside the plan gives its room to the rows
    readonly property bool tight: root.stage === "plan" && root.maxHeight < Math.round(480 * root.s)

    readonly property var order: {
        let out = [];
        if (root.stage === "plan") out = ["yes", "no"];
        else if (root.stage === "looking" || root.stage === "working") out = ["stop"];
        else if (root.stage === "error") out = root.needsPlan ? ["model", "plans"]
            : root.needsApp ? ["apps", "retry", "model"] : root.needsSignIn ? ["signin", "retry", "model"] : ["retry", "model"];
        else if (root.stage === "stopped") out = ["retry"];
        else {
            out = root.shownItems.map((_, i) => "show:" + i);
            if (root.canUndo) out.push("undo");
            out.push("@follow");
        }
        out.push("close");
        return out;
    }
    // Nothing is marked while a yes or a stop could be pressed by accident:
    // Enter needs a Tab, an arrow or a press inside the window first.
    readonly property string home: root.follows ? "@follow"
        : ["plan", "looking", "working"].includes(root.stage) ? "" : root.order[0]
    function lit(key) { return root.ring && root.cursor === key; }
    function focusCursor() {
        if (root.cursor === "@follow") followUp.input.forceActiveFocus();
        else keys.forceActiveFocus();
    }
    function setCursor(key) {
        root.cursor = key;
        root.focusCursor();
    }
    function step(by, within) {
        const list = within || root.order;
        let i = list.indexOf(root.cursor);
        i = i < 0 ? (by > 0 ? 0 : list.length - 1) : (i + by + list.length) % list.length;
        root.ring = true;
        root.setCursor(list[i]);
    }

    // a new stage puts the keyboard where the next press belongs
    // (home too: an error's kind may be known a moment after the error)
    readonly property string stageKey: root.stage + (root.plan ? root.plan.id : "") + root.home
    function arrive() {
        if (root.stage === "plan") {
            flick.contentY = 0;
            planRows.view.contentY = 0;
            const said = Job.sentence(root.plan, I18n.tr);
            if (typeof root.Accessible.announce === "function") root.Accessible.announce(said);
        }
        root.answered = "";
        if (root.stage === "plan") fresh.restart();
        root.cursor = root.home;
        Qt.callLater(root.focusCursor);
        if (root.stage !== "plan") Qt.callLater(() => flick.contentY = Math.max(0, flick.contentHeight - flick.height));
    }
    onStageKeyChanged: root.arrive()
    Component.onCompleted: root.arrive()
    onAwayChanged: if (root.away && root.stage === "plan") root.cursor = ""
    function touched() {
        if (root.stage !== "plan" || root.cursor !== "") return;
        root.ring = true;
        root.setCursor("yes");
    }
    // on top, and takes nothing: every press still reaches what is under it
    Item {
        anchors.fill: parent
        z: 10
        PointHandler { acceptedButtons: Qt.AllButtons; onActiveChanged: if (active) root.touched() }
    }

    // a press meant for Stop may land where the yes has just come
    Timer { id: fresh; interval: 400 }
    function press(yes) { if (!yes || !fresh.running) root.answer(yes); }
    function answer(yes) {
        if (!root.plan || root.answered === root.plan.id) return;
        root.answered = root.plan.id;
        root.decide(root.plan.id, yes);
    }
    function activate(key) {
        if (key.startsWith("show:")) root.open(String(root.shownItems[Number(key.slice(5))].target));
        else switch (key) {
        case "yes": root.answer(true); break;
        case "no": root.answer(false); break;
        case "stop": root.stop(); break;
        case "undo": root.undo(root.plan.id); break;
        case "apps": root.apps(); break;
        case "signin": root.account("ember-sign-in"); break;
        case "plans": root.account("ember-plan"); break;
        case "retry": root.retry(); break;
        case "model": root.model(); break;
        case "close": root.close(); break;
        }
    }
    // the window's keys; true when one was taken
    function key(event) {
        const k = event.key;
        const press = k === Qt.Key_Return || k === Qt.Key_Enter || k === Qt.Key_Space;
        // a key still held from before is not a new press
        if (press && event.isAutoRepeat === true) return true;
        if (k === Qt.Key_Escape) {
            if (root.stage === "plan") root.answer(false);
            else root.close();   // closing also stops a run that is still looking
            return true;
        }
        if (k === Qt.Key_Tab) { root.step(1); return true; }
        if (k === Qt.Key_Backtab) { root.step(-1); return true; }
        const typing = followUp.input.activeFocus;
        if (!typing && (k === Qt.Key_Left || k === Qt.Key_Right))  {
            if (root.stage !== "plan") return true;
            const toNo = (k === Qt.Key_Left) !== root.rtl;
            if (root.cursor === "") {
                root.ring = true;
                root.setCursor(toNo ? "no" : "yes");
            } else root.step(toNo ? 1 : -1, ["yes", "no"]);
            return true;
        }
        if (k === Qt.Key_Down || k === Qt.Key_Up) {
            const by = k === Qt.Key_Down ? 1 : -1;
            if (root.shownItems.length) root.step(by);
            else if (planRows.view.interactive) planRows.view.by(by * 40);
            else flick.by(by * 40);
            return true;
        }
        if (typing) return false;
        if (press) {
            if (root.cursor !== "") root.activate(root.cursor);
            return true;
        }
        // typing anywhere after a result starts the next question
        if (root.follows && event.text && event.text.charCodeAt(0) >= 32 && !(event.modifiers & (Qt.ControlModifier | Qt.AltModifier | Qt.MetaModifier))) {
            root.setCursor("@follow");
            followUp.input.insert(followUp.input.cursorPosition, event.text);
            return true;
        }
        return false;
    }
    Item { id: keys }
    Keys.onPressed: event => event.accepted = root.key(event)

    Item {
        id: head
        width: parent.width
        height: Math.max(Math.round(58 * root.s), title.height + Math.round(28 * root.s))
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
            anchors.left: parent.left
            anchors.leftMargin: Math.round(16 * root.s)
            anchors.verticalCenter: parent.verticalCenter
            face: String(root.ask && root.ask.oni || "")
            box: 30
        }
        Text2 {
            id: title
            anchors.left: badge.right
            anchors.right: closeButton.left
            anchors.leftMargin: Math.round(11 * root.s)
            anchors.rightMargin: Math.round(8 * root.s)
            anchors.verticalCenter: parent.verticalCenter
            horizontalAlignment: Text.AlignLeft
            text: root.question.replace(/\s+/g, " ").trim()
            px: 15
            w: Font.DemiBold
            wrapMode: Text.Wrap
            maximumLineCount: 2
            Accessible.role: Accessible.Heading
            Accessible.name: text
        }
        IconButton {
            id: closeButton
            anchors.right: parent.right
            anchors.rightMargin: Math.round(10 * root.s)
            anchors.verticalCenter: parent.verticalCenter
            box: 30
            glyph: "close"
            label: I18n.tr("Close")
            lit: root.lit("close")
            focusShown: lit
            onClicked: root.close()
        }
    }

    Flickable {
        id: flick
        x: root.pad
        y: head.height
        width: root.width - 2 * root.pad
        height: Math.max(0, foot.y - y)
        contentWidth: width
        contentHeight: col.height
        clip: true
        interactive: contentHeight > height + 1
        boundsBehavior: Flickable.StopAtBounds
        function by(d) { contentY = Math.max(0, Math.min(Math.max(0, contentHeight - height), contentY + d)); }
        Column {
            id: col
            width: flick.width
            spacing: Math.round(10 * root.s)

            // the model's words: quiet above a plan, the answer without one
            Text2 {
                visible: !!root.plan && root.stage !== "undone" && root.words !== "" && !root.tight
                width: parent.width
                horizontalAlignment: Text.AlignLeft
                text: root.words.trim()
                px: 12
                color: Lithic.fg3
                wrapMode: Text.Wrap
                maximumLineCount: 4
            }
            AnswerText {
                visible: !root.plan && root.words !== ""
                width: parent.width
                text: root.plan ? "" : root.words
                caret: root.stage === "looking"
                onLink: url => Qt.openUrlExternally(url)
                onCopyCode: text => Quickshell.clipboardText = text
            }
            Column {
                id: change
                // once put back the old list would no longer be true
                visible: !!root.plan && root.stage !== "undone"
                width: parent.width
                spacing: Math.round(10 * root.s)
                Accessible.role: Accessible.Grouping
                Accessible.name: Job.sentence(root.plan, I18n.tr)
                Text2 {
                    width: parent.width
                    horizontalAlignment: Text.AlignLeft
                    text: root.plan ? String(root.plan.title || "") : ""
                    px: 16
                    w: Font.DemiBold
                    color: root.stage === "plan" ? Lithic.fg : Lithic.fg2
                    wrapMode: Text.Wrap
                    elide: Text.ElideNone
                }
                PlanRows {
                    id: planRows
                    visible: !!root.plan && !root.plan.drawn && rows.length > 0
                    width: parent.width
                    rows: root.plan && !root.plan.drawn ? root.plan.rows || [] : []
                    more: root.plan && !root.plan.drawn ? Job.more(root.plan) : 0
                    quiet: root.stage !== "plan"
                    rtl: root.rtl
                    // what stands under the rows stays in view too
                    maxList: Math.max(Math.round(40 * root.s), root.maxHeight - head.height - foot.height
                        - change.y - y - Math.round((more > 0 ? 30 : 8) * root.s)
                        - (said.visible ? said.height + col.spacing : 0) - (working.visible ? working.height + col.spacing : 0)
                        - (signature.visible ? signature.height + col.spacing : 0))
                }
            }

            Column {
                visible: root.shownItems.length > 0
                width: parent.width
                spacing: Math.round(6 * root.s)
                Text2 {
                    visible: text !== ""
                    width: parent.width
                    horizontalAlignment: Text.AlignLeft
                    text: root.show ? String(root.show.title || "") : ""
                    px: 13
                    w: Font.DemiBold
                }
                ShowList {
                    width: parent.width
                    items: root.shownItems
                    cursor: root.ring ? root.cursor : ""
                    onOpen: target => root.open(target)
                }
                Text2 {
                    visible: text !== "" && !root.noted
                    width: parent.width
                    horizontalAlignment: Text.AlignLeft
                    text: root.show ? String(root.show.note || "") : ""
                    px: 12
                    color: Lithic.fg3
                    wrapMode: Text.Wrap
                    elide: Text.ElideNone
                }
            }

            // what happened, or a plain sentence when there is nothing else
            Item {
                id: said
                readonly property string line: root.finished ? String(root.page.said || "")
                    : root.stage === "stopped" ? I18n.tr("Stopped. Nothing was changed.")
                    : root.refusal ? root.refusal + "\n" + I18n.tr("Nothing was changed.")
                    : root.stage === "error" ? String(root.page.error || "") || I18n.tr("No answer came back. Try other words, or another model.")
                    : root.stage === "answer" && root.words.trim() === "" && root.shownItems.length === 0
                        ? I18n.tr("No answer came back. Try other words, or another model.") : ""
                readonly property bool bad: root.stage === "failed" || root.stage === "error"
                visible: said.line !== ""
                width: parent.width
                height: saidText.implicitHeight
                Symbol {
                    id: saidMark
                    anchors.left: parent.left
                    name: said.bad ? "error" : root.finished ? "check_circle" : "info"
                    size: 18
                    ink: said.bad ? Lithic.jasper : root.finished ? Look.doneInk : Lithic.fg3
                    chosen: Look.fillChosen
                }
                Text2 {
                    id: saidText
                    anchors.left: saidMark.right
                    anchors.right: parent.right
                    anchors.leftMargin: Math.round(9 * root.s)
                    horizontalAlignment: Text.AlignLeft
                    text: said.line
                    px: 13
                    wrapMode: Text.Wrap
                    elide: Text.ElideNone
                    Accessible.role: Accessible.StaticText
                    Accessible.name: text
                }
            }

            Item {
                id: working
                visible: root.stage === "looking" || root.stage === "working"
                width: parent.width
                height: busy.height
                Working {
                    id: mark
                    anchors.left: parent.left
                    y: Math.round((busyText.height - height) / 2)
                    active: parent.visible
                    size: Math.round(18 * root.s)
                }
                Column {
                    id: busy
                    anchors.left: mark.right
                    anchors.right: parent.right
                    anchors.leftMargin: Math.round(10 * root.s)
                    spacing: Math.round(2 * root.s)
                    Text2 {
                        id: busyText
                        width: parent.width
                        horizontalAlignment: Text.AlignLeft
                        text: root.stage === "looking" ? I18n.tr("Looking")
                            : root.progress && root.progress.total > 0 ? I18n.tr("Working, %1 of %2").arg(root.progress.done).arg(root.progress.total)
                            : I18n.tr("Working")
                        px: 13
                        color: Lithic.fg2
                        Accessible.role: Accessible.StaticText
                        Accessible.name: text
                    }
                    Text2 {
                        width: parent.width
                        horizontalAlignment: Text.AlignLeft
                        visible: text !== ""
                        text: root.progress ? String(root.progress.text || "") : ""
                        elide: Text.ElideMiddle
                        px: 12
                        color: Lithic.fg3
                    }
                }
            }
            // who gave it, as under an answer about selected text
            Text2 {
                id: signature
                readonly property var names: root.page && !working.visible && !root.tight ? [String(root.page.modelName || ""), String(root.page.providerName || "")] : ["", ""]
                visible: names[0] !== ""
                width: parent.width
                horizontalAlignment: Text.AlignLeft
                text: visible ? "<b>" + Answer.escape(names[0]) + "</b>" + (names[1] !== "" && names[1] !== names[0] ? " · " + Answer.escape(names[1]) : "") : ""
                textFormat: Text.StyledText
                px: 12
                color: Lithic.fg3
                wrapMode: Text.Wrap
                elide: Text.ElideNone
            }
        }
    }

    Column {
        id: foot
        x: Math.round(14 * root.s)
        width: root.width - 2 * x
        y: root.height - height
        topPadding: Math.round(12 * root.s)
        bottomPadding: Math.round(14 * root.s)
        spacing: Math.round(10 * root.s)
        // the note stays beside the buttons however far the rows scroll
        Shape {
            id: noteCard
            readonly property bool warns: !!(root.plan && root.plan.warn)
            visible: root.stage === "plan" && !!(root.plan && root.plan.note)
            width: parent.width
            height: noteText.implicitHeight + Math.round(18 * root.s)
            part: "card"
            fill: warns ? Lithic.alpha(Lithic.amber, 0.1) : Look.inset
            strokeColor: warns ? Lithic.alpha(Lithic.amber, 0.55) : Look.insetStroke
            strokeWidth: 1
            Symbol {
                id: warn
                visible: noteCard.warns
                anchors.left: parent.left
                anchors.leftMargin: Math.round(10 * root.s)
                anchors.verticalCenter: parent.verticalCenter
                name: "warning"
                size: 17
                ink: Lithic.amber
                chosen: Look.fillChosen
            }
            Text2 {
                id: noteText
                anchors.left: noteCard.warns ? warn.right : parent.left
                anchors.right: parent.right
                anchors.leftMargin: Math.round(8 * root.s)
                anchors.rightMargin: Math.round(10 * root.s)
                anchors.verticalCenter: parent.verticalCenter
                horizontalAlignment: Text.AlignLeft
                text: root.plan ? String(root.plan.note || "") : ""
                px: 13
                wrapMode: Text.Wrap
                elide: Text.ElideNone
            }
        }
        // laid out from the far side, so the main button ends the row
        Flow {
            width: parent.width
            layoutDirection: Qt.RightToLeft
            spacing: Math.round(8 * root.s)
            visible: root.stage !== "answer" && (!root.finished || root.canUndo)
            Chip {
                visible: root.stage === "plan"
                text: root.plan ? String(root.plan.yes || "") : ""
                tier: "accent"
                h: 36
                enabled: !!root.plan && root.answered !== root.plan.id
                lit: root.lit("yes")
                focusShown: lit
                onClicked: root.press(true)
            }
            Chip {
                visible: root.stage === "plan"
                text: I18n.tr("No")
                tier: "line"
                h: 36
                enabled: !!root.plan && root.answered !== root.plan.id
                lit: root.lit("no")
                focusShown: lit
                onClicked: root.answer(false)
            }
            Chip {
                visible: root.stage === "looking" || root.stage === "working"
                text: I18n.tr("Stop")
                glyph: "stop"
                tier: "line"
                lit: root.lit("stop")
                focusShown: lit
                onClicked: root.stop()
            }
            Chip {
                visible: root.canUndo
                text: I18n.tr("Put back")
                glyph: "undo"
                tier: "line"
                lit: root.lit("undo")
                focusShown: lit
                onClicked: root.undo(root.plan.id)
            }
            Chip {
                visible: root.needsApp
                text: I18n.tr("Open Ryoku Apps")
                trailing: "arrow_outward"
                tier: "accent"
                lit: root.lit("apps")
                focusShown: lit
                onClicked: root.apps()
            }
            Chip {
                visible: root.needsSignIn
                text: I18n.tr("Sign in")
                trailing: "arrow_outward"
                tier: "accent"
                lit: root.lit("signin")
                focusShown: lit
                onClicked: root.activate("signin")
            }
            Chip {
                visible: root.stage === "error" && !root.needsPlan || root.stage === "stopped"
                text: I18n.tr("Retry")
                glyph: "refresh"
                tier: root.needsApp || root.needsSignIn ? "quiet" : "accent"
                lit: root.lit("retry")
                focusShown: lit
                onClicked: root.retry()
            }
            Chip {
                visible: root.stage === "error"
                text: I18n.tr("Choose another model")
                trailing: "expand_more"
                tier: root.needsPlan ? "accent" : "quiet"
                lit: root.lit("model")
                focusShown: lit
                onClicked: root.model()
            }
            Chip {
                visible: root.needsPlan
                text: I18n.tr("See plans")
                trailing: "arrow_outward"
                lit: root.lit("plans")
                focusShown: lit
                onClicked: root.activate("plans")
            }
        }
        FollowUp {
            id: followUp
            placeholder: I18n.tr("Ask for something else")
            visible: root.follows
            width: parent.width
            rtl: root.rtl
            ring: root.ring
            cursor: root.cursor
            onSend: text => root.followup(text)
        }
        Text2 {
            visible: root.leftLine !== "" && !root.tight
            x: Math.round(6 * root.s)
            width: parent.width - 2 * x
            horizontalAlignment: Text.AlignLeft
            text: root.leftLine
            px: 11
            color: root.leftWarn ? Lithic.amber : Lithic.fg3
        }
    }
    // the model menu unfolds from the foot, where its button is
    function modelRect() { return Qt.rect(root.pad, foot.y, root.width - 2 * root.pad, Math.round(36 * root.s)); }
}
