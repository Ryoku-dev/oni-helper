import QtQuick
import Lithic
import Ryoku.Ui.Singletons
import "look"

// the field at the window's foot: the next question in the same thread, or
// the last one edited. While an answer writes and nothing is typed, its
// button is Stop. A question sent meanwhile stays here and goes when the
// answer is done; after a stop or an error it is the person's to send again.
Shape {
    id: root
    readonly property real s: Lithic.scaleOf(root)
    property bool writing: false
    property bool failed: false
    property bool waiting: false
    property bool editing: false
    property string placeholder: I18n.tr("Ask a follow-up")
    property string cursor: ""            // "@send" when Send holds the keyboard
    property bool ring: false
    property bool rtl: false              // the buttons then stand at the left
    property alias text: field.text
    property alias input: field
    readonly property bool hasText: field.text.trim().length > 0
    readonly property bool stops: root.writing && !root.hasText
    readonly property bool focused: field.activeFocus
    signal send(string text)
    signal stop()
    signal cancelEdit()
    part: "field"
    height: Math.round(46 * root.s)
    fill: Look.well
    strokeColor: root.focused || root.editing ? Look.wellFocus : Look.wellStroke
    strokeWidth: Look.edge(strokeColor)
    function submit() {
        if (root.hasText && root.writing) root.waiting = true;
        else if (root.hasText) root.send(field.text.trim());
        else if (root.stops) root.stop();
    }
    // later, because a sent question makes the window write again
    onWritingChanged: if (!root.writing) Qt.callLater(root.sendWaiting)
    function sendWaiting() {
        if (!root.waiting || root.writing) return;
        root.waiting = false;
        if (!root.failed) root.submit();
    }
    Symbol {
        id: lead
        x: Math.round(12 * root.s)
        anchors.verticalCenter: parent.verticalCenter
        visible: root.editing
        name: "edit"
        size: 16
        ink: Look.linkInk
    }
    TextInput {
        id: field
        x: root.rtl ? buttons.width + Math.round(11 * root.s) : root.editing ? lead.x + lead.width + Math.round(8 * root.s) : Math.round(14 * root.s)
        width: root.rtl ? root.width - x - Math.round(14 * root.s) : buttons.x - x - Math.round(6 * root.s)
        anchors.verticalCenter: parent.verticalCenter
        color: Lithic.fg
        selectionColor: Lithic.alpha(Look.accent, 0.35)
        selectedTextColor: Lithic.fg
        font.family: Look.sans
        font.pixelSize: Math.round(14 * root.s)
        renderType: Text.NativeRendering
        // Use one steady caret in the palette accent.
        cursorVisible: false
        onCursorVisibleChanged: if (cursorVisible) cursorVisible = false
        clip: true
        Accessible.role: Accessible.EditableText
        Accessible.name: hint.text
        onAccepted: root.submit()
        onTextChanged: root.waiting = false
        Keys.onEscapePressed: event => {
            if (root.editing) root.cancelEdit();
            else event.accepted = false;
        }
        Text2 {
            id: hint
            visible: field.text.length === 0
            anchors.verticalCenter: parent.verticalCenter
            width: parent.width
            horizontalAlignment: Text.AlignLeft
            text: root.editing ? I18n.tr("Edit your question") : root.placeholder
            px: 14
            color: Lithic.fg2
        }
        Rectangle {
            visible: field.activeFocus
            x: field.cursorRectangle.x
            y: (field.height - height) / 2
            width: Math.max(1, Math.round(2 * root.s))
            height: Math.round(17 * root.s)
            color: Look.accent
        }
    }
    MouseArea {
        anchors.fill: field
        cursorShape: Qt.IBeamCursor
        acceptedButtons: Qt.NoButton
    }
    Row {
        id: buttons
        anchors.right: parent.right
        anchors.rightMargin: Math.round(5 * root.s)
        anchors.verticalCenter: parent.verticalCenter
        spacing: Math.round(2 * root.s)
        IconButton {
            visible: root.editing
            box: 32; glyph: "close"; glyphSize: 17
            label: I18n.tr("Stop editing")
            onClicked: root.cancelEdit()
        }
        IconButton {
            box: 32
            glyph: root.stops ? "stop" : root.waiting ? "schedule" : root.editing ? "check" : "arrow_upward"
            glyphSize: 17
            label: root.stops ? I18n.tr("Stop the answer") : root.waiting ? I18n.tr("Waiting") : root.editing ? I18n.tr("Send the edited question") : I18n.tr("Send")
            tier: root.hasText ? "accent" : root.stops ? "tonal" : "quiet"
            chosen: root.stops
            enabled: root.hasText || root.stops
            lit: root.ring && root.cursor === "@send"
            focusShown: root.ring && root.cursor === "@send"
            onClicked: root.submit()
        }
    }
}
