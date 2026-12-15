import QtQuick
import Lithic

// a model's or voice's mark: its initial on a tinted chip, or Oni's own on its accent tile
Shape {
    id: root
    readonly property real s: Lithic.scaleOf(root)
    property string letter: "?"
    property color tint: Lithic.lapis
    property real box: 20
    property bool oni: false
    // Oni's tile is cut like its brand mark; a model's initial sits on an avatar
    part: root.oni ? "" : "badge"
    cut: root.oni ? Math.round(root.box * LithicTokens.size.brandCutRatio) : partCut(part, partTo)
    width: Math.round(root.box * root.s); height: width
    fill: root.oni ? Look.brandFill : Lithic.alpha(root.tint, Look.dark ? 0.24 : 0.16)
    Text {
        visible: !root.oni
        anchors.centerIn: parent
        text: root.letter
        color: Lithic.mix(root.tint, Lithic.fg, 0.25)
        font.family: Look.sans
        font.pixelSize: Math.round(root.box * 0.52 * root.s)
        font.weight: Font.DemiBold
        renderType: Text.NativeRendering
    }
    OniMark { visible: root.oni; anchors.centerIn: parent; size: Math.round(root.box * (root.box <= 20 ? 0.8 : 0.72) * root.s); ink: Look.brandInk }
}
