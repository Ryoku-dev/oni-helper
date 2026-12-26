pragma ComponentBehavior: Bound

import QtQuick
import Lithic
import Ryoku.Ui.Singletons
import "look"

// What a tool found, each a press away from opening in its app.
Column {
    id: root
    readonly property real s: Lithic.scaleOf(root)
    property var items: []
    property string cursor: ""        // "show:<index>"
    signal open(string target)
    spacing: Math.round(4 * root.s)

    Repeater {
        model: root.items
        delegate: Shape {
            id: row
            required property var modelData
            required property int index
            readonly property bool lit: root.cursor === "show:" + index
            readonly property bool hovered: area.containsMouse || row.lit
            width: root.width
            height: texts.implicitHeight + Math.round(16 * root.s)
            part: "menuItem"
            fill: area.pressed ? Look.press : row.hovered ? Look.hover : Look.inset
            strokeColor: Look.insetStroke
            strokeWidth: Look.edge(strokeColor)
            Accessible.role: Accessible.Button
            Accessible.name: [modelData.label, modelData.detail].filter(Boolean).join(", ")
            Accessible.onPressAction: root.open(String(modelData.target))
            Column {
                id: texts
                anchors.left: parent.left
                anchors.right: go.left
                anchors.leftMargin: Math.round(12 * root.s)
                anchors.rightMargin: Math.round(8 * root.s)
                anchors.verticalCenter: parent.verticalCenter
                Text2 { width: parent.width; horizontalAlignment: Text.AlignLeft; elide: Text.ElideMiddle; text: String(row.modelData.label || ""); px: 13; w: Font.Medium }
                Text2 { width: parent.width; horizontalAlignment: Text.AlignLeft; elide: Text.ElideMiddle; visible: text !== ""; text: String(row.modelData.detail || ""); px: 12; color: Lithic.fg3 }
            }
            Symbol {
                id: go
                anchors.right: parent.right
                anchors.rightMargin: Math.round(10 * root.s)
                anchors.verticalCenter: parent.verticalCenter
                name: "arrow_outward"
                size: 16
                ink: Lithic.fg3
            }
            MouseArea {
                id: area
                anchors.fill: parent
                hoverEnabled: true
                cursorShape: Qt.PointingHandCursor
                onClicked: root.open(String(row.modelData.target))
            }
            FocusRing {
                anchors.fill: parent
                anchors.margins: -outset
                keyboardFocusVisible: row.lit
                part: row.part
            }
        }
    }
}
