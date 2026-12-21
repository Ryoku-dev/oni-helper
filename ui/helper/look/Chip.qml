pragma ComponentBehavior: Bound

import QtQuick
import Lithic

// A labelled button. tier: quiet (the text button) | line (the outlined one) |
// tonal | accent (the one filled action)
Shape {
    id: root
    readonly property real s: Lithic.scaleOf(root)
    property string text: ""
    property string glyph: ""
    property string trailing: ""        // a trailing glyph (expand_more, open_in_new)
    property string keyHint: ""         // a cap drawn after the label (↵)
    property string tier: "quiet"
    property real h: 32
    property bool lit: false
    property bool chosen: false
    property bool focusShown: false
    property real px: 13
    property real maxTextWidth: Infinity
    readonly property bool hovered: area.containsMouse || root.lit
    readonly property bool pressed: area.pressed
    readonly property real inset: Math.round((root.text.length > 0 ? 12 : 8) * root.s)
    readonly property color ink: root.tier === "accent" ? Look.onAccent
        : root.tier === "tonal" ? Look.tonalInk
        : root.tier === "line" ? Lithic.paint("buttonLineInk") : Lithic.paint("buttonQuietInk")
    readonly property color rest: root.tier === "accent" ? Look.accent
        : root.tier === "tonal" ? Look.tonal
        : root.tier === "line" ? Lithic.paint("buttonLine")
        : root.chosen ? Look.cursorRow : "transparent"
    signal clicked()

    part: "button"
    partTo: "buttonPress"
    morph: root.pressed ? 1 : 0
    Behavior on morph { NumberAnimation { duration: Look.dur(Look.pressMs) } }
    implicitHeight: Math.round(root.h * root.s)
    implicitWidth: Math.ceil(row.implicitWidth + root.inset * 2)
    width: implicitWidth; height: implicitHeight
    fill: Qt.colorEqual(root.rest, "transparent") ? (root.pressed ? Look.press : root.hovered ? Look.hover : "transparent")
        : root.hovered ? Lithic.hoverFill(root.rest) : root.rest
    strokeColor: root.tier === "line" ? Lithic.paint("buttonLineStroke") : "transparent"
    strokeWidth: Look.edge(root.strokeColor)
    opacity: enabled ? 1 : Lithic.disabledOpacity
    Behavior on fill { ColorAnimation { duration: Look.dur(root.hovered ? Look.hoverInMs : Look.hoverOutMs) } }

    Accessible.role: Accessible.Button
    Accessible.name: root.text
    Accessible.onPressAction: root.clicked()

    Row {
        id: row
        anchors.centerIn: parent
        anchors.verticalCenterOffset: root.pressed ? Lithic.pressSink * root.s : 0
        spacing: Math.round(6 * root.s)
        Symbol {
            anchors.verticalCenter: parent.verticalCenter
            visible: root.glyph.length > 0
            name: root.glyph; size: 17; ink: root.ink
            chosen: root.chosen && Look.fillChosen
        }
        Text2 {
            anchors.verticalCenter: parent.verticalCenter
            visible: root.text.length > 0
            width: Math.min(implicitWidth, root.maxTextWidth)
            elide: Text.ElideRight
            text: root.text; px: root.px; w: Font.Medium; color: root.ink
        }
        KeyCap {
            anchors.verticalCenter: parent.verticalCenter
            visible: root.keyHint.length > 0
            key: root.keyHint
            ink: root.tier === "accent" ? Lithic.alpha(Look.onAccent, 0.75) : Lithic.fg3
            onAccent: root.tier === "accent"
        }
        Symbol {
            anchors.verticalCenter: parent.verticalCenter
            visible: root.trailing.length > 0
            name: root.trailing; size: 16; ink: Lithic.alpha(root.ink, 0.8)
        }
    }
    MouseArea {
        id: area
        anchors.fill: parent
        hoverEnabled: true
        cursorShape: Qt.PointingHandCursor
        onClicked: root.clicked()
    }
    FocusRing {
        anchors.fill: parent
        anchors.margins: -outset
        keyboardFocusVisible: root.focusShown
        part: root.part
    }
}
