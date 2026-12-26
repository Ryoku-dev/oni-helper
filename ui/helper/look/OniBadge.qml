import QtQuick
import Lithic

// Oni's brand: its mark (the app icon, dev.ryoku.oni.svg) in onSel on an
// accent tile, cut like Lithic's BrandMark, each design turning the cut into
// its own corner
Shape {
    id: root
    readonly property real s: Lithic.scaleOf(root)
    property real box: 28
    // the mark's share of the tile: a small tile gives it more, so its
    // windows stay open
    readonly property real share: root.box <= 20 ? 0.8 : root.box <= 24 ? 0.74 : 0.7
    // an app's oni, by its name in ../faces; Oni's own mark without one
    property string face: ""
    readonly property bool faced: portrait.status === Image.Ready
    part: ""
    cut: Math.round(root.box * LithicTokens.size.brandCutRatio)
    width: Math.round(root.box * root.s)
    height: width
    fill: root.faced ? "transparent" : Look.brandFill
    Accessible.ignored: true
    Image {
        id: portrait
        anchors.fill: parent
        source: /^[a-z-]+$/.test(root.face) ? Qt.resolvedUrl("../faces/" + root.face + ".png") : ""
        mipmap: true
    }
    OniMark {
        visible: !root.faced
        anchors.centerIn: parent
        size: Math.round(root.box * root.share * root.s)
        ink: Look.brandInk
    }
}
