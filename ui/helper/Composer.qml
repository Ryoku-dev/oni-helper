pragma ComponentBehavior: Bound

import QtQuick
import Lithic
import Ryoku.Ui.Singletons
import "look"
import "payload.js" as Payload
import "job.js" as Job

// The prompt owns focus immediately. Tab walks the visible attachments,
// the model chip and send button. The selection can be inspected in place.
Bubble {
    id: root
    part: "dialog"
    property string setup: ""
    // the status's fix: an ember-* one is solved in the Ryoku Account
    property string fix: ""
    readonly property bool ember: root.fix.indexOf("ember") === 0
    property string harness: ""
    property string quote: ""
    property string quoteSource: ""
    // a browser selection also carries its site name, so the sends line says so
    property bool browserQuote: false
    // The chosen read-aloud voice, so the line names a cloud one (payload.js).
    property string voice: ""
    // [{ key, glyph, text, on }]
    property var context: []
    property string modelName: ""
    property bool oniModel: true
    property string modelLetter: ""
    property bool modelOpen: false
    // the app being asked; null for a question about the screen
    property var ask: null
    property string leftLine: ""
    property string freeLine: ""
    property bool leftWarn: false
    property bool rtl: false
    readonly property string why: root.ask && root.ask.why || ""
    readonly property string whereLine: Job.where(root.ask)
    property bool ring: false
    property string cursor: "@input"      // a chip key, @chip, @alt, @input, @send
    property alias text: input.text
    readonly property bool hasText: input.text.trim().length > 0
    signal send(string text)
    signal toggleContext(string key)
    signal openActions()
    signal recall()
    signal close()
    signal discard()   // the X: a deliberate dismiss, the draft goes with it
    signal settings()
    signal model()     // the model menu, in place
    signal account()   // Ember's fix in the Ryoku Account
    signal apps()      // Ryoku Apps, where what an app is missing is installed
    // x positions do not mirror by themselves
    function side(x, w, room) { return root.rtl ? room - x - w : x; }
    LayoutMirroring.enabled: root.rtl

    width: Math.round(504 * root.s)
    height: col.implicitHeight
    // the tallest the composer gets, so the host can place it once and keep its top
    readonly property real lineH: Math.max(1, input.contentHeight / Math.max(1, input.lineCount))
    readonly property real capHeight: root.lineH * 5
    readonly property int shownLines: Math.round(view.height / root.lineH)
    readonly property int lineCount: input.lineCount
    readonly property real quoteRoom: quoteBlock.visible ? quoteBlock.openMax - quoteBlock.height : 0
    readonly property real maxHeight: col.implicitHeight - inputRow.height + root.quoteRoom
        + Math.max(Math.round(66 * root.s), root.capHeight + Math.round(34 * root.s))

    // space between the sends line's text and the card's bottom edge
    readonly property real sendsGap: root.height - (sendsText.y + sendsText.contentHeight)
    // signed out, signing in is the way on; else another model
    readonly property bool signIn: root.ember && !root.why && root.fix === "ember-sign-in"
    readonly property bool onboarding: root.setup !== "" || root.why !== ""
    readonly property string sendsLine: Payload.sends({
        quote: root.quote, browser: root.browserQuote, context: root.context, voice: root.voice
    })
    readonly property string modelLabel: (root.harness === "pi" ? "Pi · " : root.harness === "omp" ? "OMP · " : "") + root.modelName
    readonly property var order: {
        if (root.why) return ["@chip", "@close"];
        if (root.onboarding) return ["@chip", "@alt", "@close"];
        const out = ["@input"];
        if (root.quote) out.push("@quote");
        for (const item of root.context) out.push(item.key);
        if (root.quote) out.push("@actions");
        out.push("@chip", "@send", "@close");
        return out;
    }
    // text put there for the person, with the caret after it
    function fill(value) {
        input.text = value;
        input.cursorPosition = input.text.length;
    }
    // the app's button may bring a question with it: put in the field, not sent. The Enter
    // that opened the bubble, held or tapped twice, is no yes to a question nobody has read here
    property real filledAt: 0
    function sends(event) { return event.isAutoRepeat !== true && Date.now() - root.filledAt > 600; }
    onAskChanged: Qt.callLater(() => {
        // the box can be gone by now
        if (!root?.ask?.question) return;
        root.fill(root.ask.question);
        root.filledAt = Date.now();
    })
    function focusInput() {
        if (root.onboarding) {
            root.cursor = "@chip";
            keys.forceActiveFocus();
        } else {
            root.cursor = "@input";
            input.forceActiveFocus();
        }
    }
    onOnboardingChanged: if (root.activeFocus) root.focusInput()
    function step(by) {
        const list = root.order.filter(k => k !== "@send" || root.hasText);
        let i = list.indexOf(root.cursor);
        i = i < 0 ? 0 : (i + by + list.length) % list.length;
        root.cursor = list[i];
        root.ring = true;
        if (root.cursor === "@input") input.forceActiveFocus();
        else keys.forceActiveFocus();
    }
    // the model chip's place in the card, for the menu to unfold from
    function chipRect() {
        const it = !root.onboarding ? modelChip : root.signIn || !root.ember ? setupAlt : setupMain;
        const p = it.mapToItem(root, 0, 0);
        return Qt.rect(p.x, p.y, it.width, it.height);
    }
    function activate(key) {
        if (key === "@chip" && root.why) root.apps();
        else if (key === "@chip" && root.onboarding) { if (root.signIn) root.account(); else if (root.ember) root.model(); else root.settings(); }
        else if (key === "@alt") { if (root.ember && !root.signIn) root.account(); else root.model(); }
        else if (key === "@chip") root.model();
        else if (key === "@close") root.discard();
        else if (key === "@quote") quoteBlock.toggled();
        else if (key === "@actions") root.openActions();
        else if (key === "@send") root.submit();
        else if (key === "@input") input.forceActiveFocus();
        else root.toggleContext(key);
    }
    function submit() {
        if (root.onboarding) root.activate("@chip");
        else if (root.hasText) root.send(input.text.trim());
    }
    // keys that reach the composer while the input does not hold them
    function key(event) {
        const k = event.key;
        if (root.onboarding && (k === Qt.Key_Return || k === Qt.Key_Enter || k === Qt.Key_Space)) {
            if (root.sends(event)) root.activate(root.cursor === "@close" || root.cursor === "@alt" ? root.cursor : "@chip");
            return true;
        }
        if (k === Qt.Key_Tab) { root.step(1); return true; }
        if (k === Qt.Key_Backtab) { root.step(-1); return true; }
        if (k === Qt.Key_Down && (event.modifiers & Qt.AltModifier)) { root.model(); return true; }
        if (k === Qt.Key_Escape) { root.close(); return true; }
        if (root.cursor !== "@input" && (k === Qt.Key_Return || k === Qt.Key_Enter || k === Qt.Key_Space)) {
            root.activate(root.cursor);
            return true;
        }
        if (root.cursor !== "@input" && (k === Qt.Key_Left || k === Qt.Key_Right)) { root.step(k === Qt.Key_Left ? -1 : 1); return true; }
        return false;
    }

    Item { id: keys }
    Keys.onPressed: event => event.accepted = root.key(event)

    Column {
        id: col
        width: parent.width
        Item {
            visible: root.quote.length > 0 && !root.onboarding
            width: parent.width
            height: quoteBlock.height + Math.round(14 * root.s)
            QuoteBlock {
                id: quoteBlock
                x: Math.round(14 * root.s)
                y: x
                width: parent.width - 2 * x
                text: root.quote
                source: root.quoteSource
                focusShown: root.ring && root.cursor === "@quote"
                onToggled: expanded = !expanded
            }
        }
        Item {
            id: inputRow
            width: parent.width
            height: Math.max(Math.round(66 * root.s), view.height + Math.round(34 * root.s))
            OniBadge {
                id: badge
                x: root.side(Math.round(16 * root.s), width, parent.width)
                y: Math.round(16 * root.s)
                face: root.ask && root.ask.oni || ""
                box: 34
            }
            IconButton {
                id: closeButton
                LayoutMirroring.enabled: root.rtl
                anchors.right: parent.right
                anchors.rightMargin: Math.round(12 * root.s)
                y: Math.round(16 * root.s)
                glyph: "close"
                label: I18n.tr("Close")
                lit: root.ring && root.cursor === "@close"
                focusShown: lit
                onClicked: root.discard()
            }
            Column {
                visible: root.onboarding
                x: root.side(Math.round(62 * root.s), width, parent.width)
                anchors.verticalCenter: parent.verticalCenter
                width: parent.width - Math.round(112 * root.s)
                spacing: Math.round(3 * root.s)
                Text2 { width: parent.width; horizontalAlignment: root.rtl ? Text.AlignRight : Text.AlignLeft; text: root.ask ? I18n.tr("Ask %1").arg(root.ask.name) : I18n.tr("Oni Helper"); w: Font.DemiBold; px: 16 }
                Text2 { horizontalAlignment: root.rtl ? Text.AlignRight : Text.AlignLeft; text: root.why || root.setup; color: Lithic.fg2; px: 13; width: parent.width; wrapMode: Text.WordWrap }
            }
            // Five whole lines show; past that the text scrolls with the caret and
            // a thin bar says there is more.
            Flickable {
                id: view
                visible: !root.onboarding
                x: root.side(Math.round(62 * root.s), width, parent.width)
                y: Math.round((parent.height - height) / 2)
                width: parent.width - Math.round(114 * root.s)
                height: Math.min(input.contentHeight, root.capHeight)
                contentWidth: width
                contentHeight: input.height
                clip: true
                interactive: contentHeight > height
                boundsBehavior: Flickable.StopAtBounds
                Rectangle {
                    visible: view.contentHeight > view.height + 1
                    parent: view.parent
                    x: view.x + view.width - width
                    y: view.y + view.visibleArea.yPosition * view.height
                    width: Math.max(2, Math.round(3 * root.s))
                    height: view.visibleArea.heightRatio * view.height
                    color: Lithic.fg2
                    opacity: 0.6
                }
            TextEdit {
                id: input
                textFormat: TextEdit.PlainText
                width: view.width - Math.round(8 * root.s)
                onCursorRectangleChanged: {
                    const r = cursorRectangle;
                    if (r.y < view.contentY) view.contentY = r.y;
                    else if (r.y + r.height > view.contentY + view.height) view.contentY = r.y + r.height - view.height;
                }
                wrapMode: TextEdit.Wrap
                color: Lithic.fg
                selectionColor: Lithic.alpha(Lithic.sel, 0.35)
                selectedTextColor: Lithic.fg
                font.family: Look.sans
                font.pixelSize: Math.round(16 * root.s)
                renderType: Text.NativeRendering
                // Use one steady caret in the palette accent.
                cursorVisible: false
                onCursorVisibleChanged: if (cursorVisible) cursorVisible = false
                clip: true
                Accessible.role: Accessible.EditableText
                Accessible.name: placeholder.text
                onActiveFocusChanged: if (activeFocus) {
                    root.cursor = "@input";
                }
                Keys.onPressed: event => {
                    const k = event.key;
                    if ((k === Qt.Key_Return || k === Qt.Key_Enter) && !(event.modifiers & Qt.ShiftModifier)) {
                        if (root.sends(event)) root.submit();
                        event.accepted = true;
                    } else if (root.quote && input.text.length === 0 && (k === Qt.Key_Down && !(event.modifiers & Qt.AltModifier) || k === Qt.Key_Slash)) {
                        root.openActions();
                        event.accepted = true;
                    } else if (input.text.length === 0 && k === Qt.Key_Up) {
                        root.recall();
                        event.accepted = true;
                    } else if (input.text.length === 0 && k === Qt.Key_Backspace) {
                        for (let i = root.context.length - 1; i >= 0; --i) {
                            if (root.context[i].on) { root.toggleContext(root.context[i].key); break; }
                        }
                        event.accepted = true;
                    } else {
                        event.accepted = root.key(event);
                    }
                }
                Text2 {
                    id: placeholder
                    visible: input.text.length === 0
                    anchors.verticalCenter: parent.verticalCenter
                    width: parent.width
                    horizontalAlignment: root.rtl ? Text.AlignRight : Text.AlignLeft
                    text: root.ask ? I18n.tr("Ask %1").arg(root.ask.name)
                        : root.quote.length ? I18n.tr("Ask about the selection")
                        : root.context.some(item => item.key === "image" && item.on) ? I18n.tr("Ask about this image")
                        : I18n.tr("Ask Oni anything")
                    px: 16
                    color: Lithic.fg2
                }
                Rectangle {
                    visible: input.activeFocus
                    x: input.cursorRectangle.x
                    y: input.cursorRectangle.y + (input.cursorRectangle.height - height) / 2
                    width: Math.max(1, Math.round(2 * root.s))
                    height: Math.round(18 * root.s)
                    color: Look.accent
                }
            }
            }
        }
        // where the person is and what is selected: what the app will be told.
        // A plain question has its chips below, so its free asks stand here
        Text2 {
            visible: !root.onboarding && text !== ""
            x: root.side(Math.round(62 * root.s), width, parent.width)
            width: parent.width - Math.round(78 * root.s)
            horizontalAlignment: root.rtl ? Text.AlignRight : Text.AlignLeft
            text: root.ask ? root.whereLine : root.freeLine
            px: 12
            color: !root.ask && root.leftWarn ? Lithic.amber : Lithic.fg2
            wrapMode: Text.Wrap
            maximumLineCount: 2
        }
        Item {
            width: parent.width
            height: Math.round(54 * root.s)
            Text2 {
                // the plain question box has its chips here
                id: leftText
                visible: !!root.ask && root.leftLine !== "" && !root.onboarding
                x: root.side(Math.round(16 * root.s), width, parent.width)
                y: Math.round(13 * root.s)
                width: Math.min(implicitWidth, parent.width - Math.round(84 * root.s) - modelChip.width)
                text: root.leftLine
                px: 11
                color: root.leftWarn ? Lithic.amber : Lithic.fg2
            }
            Row {
                visible: !root.onboarding
                id: contextRow
                x: Math.round(12 * root.s)
                y: Math.round(5 * root.s)
                spacing: Math.round(2 * root.s)
                Repeater {
                    model: root.context
                    delegate: Chip {
                        id: attachment
                        required property var modelData
                        readonly property string details: modelData.tip || ""
                        z: details !== "" ? 1 : 0
                        maxTextWidth: details !== "" ? Math.round(150 * root.s) : Infinity
                        Accessible.description: details
                        h: 32
                        px: 12
                        glyph: modelData.on ? "check" : modelData.glyph
                        text: modelData.text
                        tier: modelData.on ? "tonal" : "quiet"
                        lit: root.ring && root.cursor === modelData.key
                        focusShown: lit
                        onClicked: root.toggleContext(modelData.key)
                        onHoveredChanged: {
                            pageTip.visible = false;
                            if (hovered && details) tipDelay.restart();
                            else tipDelay.stop();
                        }
                        Timer { id: tipDelay; interval: Look.tipDelay; onTriggered: pageTip.visible = true }
                        Tip {
                            id: pageTip
                            visible: false
                            y: -height - Math.round(6 * root.s)
                            text: attachment.details
                            maxTextWidth: Math.round(300 * root.s)
                        }
                    }
                }
                Chip {
                    visible: root.quote.length > 0
                    glyph: "bolt"
                    text: I18n.tr("Quick actions")
                    trailing: "expand_more"
                    px: 12
                    lit: root.ring && root.cursor === "@actions"
                    focusShown: lit
                    onClicked: root.openActions()
                }
            }
            IconButton {
                id: sendButton
                visible: !root.onboarding
                LayoutMirroring.enabled: root.rtl
                anchors.right: parent.right
                anchors.rightMargin: Math.round(14 * root.s)
                y: Math.round(3 * root.s)
                box: 36
                glyph: "arrow_upward"
                glyphSize: 21
                label: I18n.tr("Send")
                Accessible.description: root.ask ? root.whereLine : sendsLine
                tier: root.hasText ? "accent" : "tonal"
                enabled: root.hasText
                lit: root.ring && root.cursor === "@send"
                focusShown: lit
                onClicked: root.submit()
            }
            ModelChip {
                id: modelChip
                visible: !root.onboarding
                name: root.modelLabel
                oni: root.oniModel
                letter: root.modelLetter
                open: root.modelOpen
                h: 30
                room: root.ask ? 190 : Math.max(40, (sendButton.x - contextRow.x - contextRow.width - Math.round(80 * root.s)) / root.s)
                LayoutMirroring.enabled: root.rtl
                anchors.right: sendButton.left
                anchors.rightMargin: Math.round(8 * root.s)
                y: Math.round(6 * root.s)
                lit: root.ring && root.cursor === "@chip"
                focusShown: lit
                onClicked: root.model()
            }
            Row {
                visible: root.onboarding
                x: root.side(Math.round(62 * root.s), width, parent.width)
                y: Math.round(3 * root.s)
                spacing: Math.round(14 * root.s)
                // Ember not ready: another model is the way on, its account the fix
                Chip {
                    id: setupMain
                    text: root.why ? I18n.tr("Open Ryoku Apps") : root.signIn ? I18n.tr("Sign in") : root.ember ? I18n.tr("Choose another model") : I18n.tr("Open Oni Helper settings")
                    tier: "accent"
                    trailing: !root.why && root.ember && !root.signIn ? "expand_more" : "arrow_outward"
                    lit: root.ring && root.cursor === "@chip"
                    focusShown: lit
                    onClicked: root.activate("@chip")
                }
                Chip {
                    id: setupAlt
                    visible: !root.why
                    text: !root.ember || root.signIn ? I18n.tr("Choose another model") : root.fix === "ember-plan" ? I18n.tr("See plans") : I18n.tr("Open Ryoku Account")
                    lit: root.ring && root.cursor === "@alt"
                    focusShown: lit
                    onClicked: root.activate("@alt")
                }
            }
        }
        Text2 {
            id: sendsText
            visible: !root.onboarding && !root.ask
            x: Math.round(14 * root.s)
            width: parent.width - 2 * x
            // room below, or the line sits on the card's bottom border
            bottomPadding: Math.round(10 * root.s)
            text: root.sendsLine
            px: 11
            color: Lithic.fg2
            elide: Text.ElideRight
        }
    }
}
