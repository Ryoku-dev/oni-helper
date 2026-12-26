pragma ComponentBehavior: Bound

import QtQuick
import Lithic
import Ryoku.Ui.Singletons
import "look"

// A plan's changes: what on one side, the old and the new value on the other,
// the new one stronger. A row too wide for one line stacks. Six show, then
// the list scrolls.
Column {
    id: root
    readonly property real s: Lithic.scaleOf(root)
    property var rows: []
    property int more: 0
    property bool quiet: false
    property bool rtl: false
    property real maxList: 100000     // the room the screen leaves the rows
    readonly property int shown: 6
    readonly property alias view: list
    spacing: Math.round(6 * root.s)

    Flickable {
        id: list
        width: root.width
        height: {
            const last = items.count > root.shown ? items.itemAt(root.shown - 1) : null;
            return Math.min(root.maxList, last ? last.y + last.height : col.height);
        }
        contentWidth: width
        contentHeight: col.height
        clip: true
        interactive: contentHeight > height + 1
        boundsBehavior: Flickable.StopAtBounds
        function by(d) { contentY = Math.max(0, Math.min(contentHeight - height, contentY + d)); }
        Column {
            id: col
            // the thumb is mirrored to the left, so the rows make room there
            x: root.rtl ? list.width - width : 0
            width: list.width - (list.interactive ? Math.round(10 * root.s) : 0)
            spacing: Math.round(2 * root.s)
            Repeater {
                id: items
                model: root.rows
                delegate: Item {
                    id: row
                    required property var modelData
                    readonly property string from: String(modelData.from || "")
                    readonly property string to: String(modelData.to || "")
                    readonly property real gap: Math.round(12 * root.s)
                    readonly property real arrowW: row.from !== "" ? arrow.width + 2 * values.spacing : 0
                    readonly property bool stacked: label.implicitWidth + row.gap + old.implicitWidth + row.arrowW + now.implicitWidth > width
                    readonly property real room: (row.stacked ? width : width - row.gap - Math.min(label.implicitWidth, width * 0.45)) - row.arrowW
                    width: col.width
                    height: (row.stacked && (row.to !== "" || row.from !== "") ? label.height + values.height : Math.max(label.height, values.height)) + Math.round(10 * root.s)
                    Text2 {
                        id: label
                        anchors.left: parent.left
                        anchors.top: parent.top
                        anchors.topMargin: Math.round(5 * root.s)
                        width: row.stacked ? parent.width : Math.min(implicitWidth, parent.width - row.gap - values.width)
                        horizontalAlignment: Text.AlignLeft
                        elide: Text.ElideMiddle
                        text: String(row.modelData.label || "")
                        px: 13
                        color: root.quiet ? Lithic.fg3 : Lithic.fg
                    }
                    Row {
                        id: values
                        anchors.right: row.stacked ? undefined : parent.right
                        anchors.left: row.stacked ? parent.left : undefined
                        y: row.stacked ? label.y + label.height : label.y
                        spacing: Math.round(6 * root.s)
                        Text2 {
                            id: old
                            visible: row.from !== ""
                            width: Math.min(implicitWidth, Math.max(row.room - now.implicitWidth, row.room / 2))
                            elide: Text.ElideMiddle
                            text: row.from
                            px: 13
                            color: Lithic.fg3
                        }
                        Symbol {
                            id: arrow
                            anchors.verticalCenter: now.verticalCenter
                            // a value on its own line says it is the new one
                            visible: row.from !== "" || row.stacked && row.to !== ""
                            name: root.rtl ? "arrow_back" : "arrow_forward"
                            size: 14
                            ink: Lithic.fg3
                        }
                        Text2 {
                            id: now
                            width: Math.min(implicitWidth, row.room - (old.visible ? old.width : arrow.visible ? arrow.width + values.spacing : 0))
                            elide: Text.ElideMiddle
                            text: row.to
                            px: 13
                            w: Font.DemiBold
                            color: root.quiet ? Lithic.fg2 : Lithic.fg
                        }
                    }
                }
            }
        }
        Rectangle {
            parent: list
            visible: list.interactive
            anchors.right: parent.right
            y: list.visibleArea.yPosition * list.height
            width: Math.max(2, Math.round(3 * root.s))
            height: list.visibleArea.heightRatio * list.height
            color: Lithic.alpha(Lithic.fg2, 0.5)
        }
    }
    Text2 {
        visible: root.more > 0
        width: root.width
        horizontalAlignment: Text.AlignLeft
        text: I18n.tr("and %1 more").arg(root.more)
        px: 12
        color: Lithic.fg3
    }
}
