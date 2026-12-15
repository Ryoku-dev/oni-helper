import QtQuick
import Lithic

// one key cap; known keys draw their mark, others their word
Shape {
    id: root
    readonly property real s: Lithic.scaleOf(root)
    property string key: ""
    property color ink: Lithic.fg3
    property bool onAccent: false
    readonly property var marks: ({ "Enter": "keyboard_return", "Up": "arrow_upward", "Down": "arrow_downward",
        "Left": "arrow_back", "Right": "arrow_forward", "Tab": "keyboard_tab", "Shift": "shift" })
    readonly property string mark: root.marks[root.key] || ""
    part: "key"
    height: Math.round(18 * root.s)
    width: Math.max(height, Math.ceil((root.mark.length ? g.implicitWidth : t.implicitWidth) + 8 * root.s))
    // on a filled plane a cap is a share of its own ink
    fill: root.onAccent ? Lithic.alpha(root.ink, 0.12) : Look.cap
    strokeColor: root.onAccent ? "transparent" : Look.capStroke
    strokeWidth: Look.edge(strokeColor)
    Symbol { id: g; anchors.centerIn: parent; visible: root.mark.length > 0; name: root.mark; size: 12; ink: root.ink }
    Text {
        id: t
        anchors.centerIn: parent
        visible: root.mark.length === 0
        text: root.key
        color: root.ink
        font.family: Look.monoMicro ? Look.mono : Look.sans
        font.pixelSize: Math.round((Look.monoMicro ? 8 : 10) * root.s)
        font.weight: Look.monoMicro ? Font.Normal : Font.Medium
        font.capitalization: Look.monoMicro ? Font.AllUppercase : Font.MixedCase
        renderType: Text.NativeRendering
    }
}
