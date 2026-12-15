pragma ComponentBehavior: Bound

import QtQuick
import QtQuick.Effects
import Lithic

// Every floating helper plane: the design's own lift (shadow layers), then the
// plane with its edge, both the paints of the part it names. Content goes in
// `content`. Inside an Unfold the moving face is drawn there, and the bubble
// lends only its content (bare).
Item {
    id: root
    readonly property real s: Lithic.scaleOf(root)
    property string part: "menu"
    // the corner may come from another part than the paint: a pill floats like a toolbar
    property string shapePart: root.part
    property color fill: Lithic.paint(root.part)
    property color stroke: Lithic.paint(root.part + "Stroke")
    property bool lifted: true
    property bool bare: false
    default property alias content: body.data
    readonly property real radius: Look.corner(root.shapePart, root.width, root.height, root.s)

    Repeater {
        model: root.lifted && !root.bare ? Look.shadows : []
        delegate: RectangularShadow {
            required property var modelData
            anchors.fill: parent
            offset.y: modelData.y * root.s
            blur: modelData.blur * root.s
            spread: modelData.spread * root.s
            radius: Look.rounded ? root.radius : root.radius * 0.6
            color: Qt.rgba(Lithic.scrim.r, Lithic.scrim.g, Lithic.scrim.b, modelData.a)
        }
    }
    Shape {
        visible: !root.bare
        anchors.fill: parent
        part: root.shapePart
        fill: root.fill
        strokeColor: root.stroke
        strokeWidth: Look.edge(root.stroke)
    }
    Item { id: body; anchors.fill: parent }
}
