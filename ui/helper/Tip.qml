pragma ComponentBehavior: Bound

import QtQuick
import Lithic
import "look"

// A tooltip: a name, and the keys that do the same, under its control
Bubble {
    id: root
    property string text: ""
    property var keys: []
    property real maxTextWidth: Infinity
    part: "tooltip"
    width: row.implicitWidth + Math.round(20 * root.s)
    height: Math.max(Math.round(28 * root.s), label.implicitHeight + Math.round(10 * root.s))
    Row {
        id: row
        anchors.centerIn: parent
        spacing: Math.round(6 * root.s)
        Text2 {
            id: label
            anchors.verticalCenter: parent.verticalCenter
            width: Math.min(implicitWidth, root.maxTextWidth)
            wrapMode: Text.Wrap
            text: root.text; px: 12; w: Font.Medium
            color: Lithic.paint("tooltipInk")
        }
        Repeater {
            model: root.keys
            KeyCap {
                required property string modelData
                y: (row.height - height) / 2
                key: modelData
                onAccent: true
                ink: Lithic.alpha(Lithic.paint("tooltipInk"), 0.75)
            }
        }
    }
}
