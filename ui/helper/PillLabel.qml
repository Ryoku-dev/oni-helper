pragma ComponentBehavior: Bound

import QtQuick
import Lithic
import "look"
import "pill.js" as PillUse

// A pill button's name beside its glyph, cut on a whole word to fit maxW.
Text2 {
    id: root
    property string full: ""
    property real maxW: 80
    anchors.verticalCenter: parent.verticalCenter
    px: 13; w: Font.Medium
    color: parent.ink
    text: PillUse.cut(root.full, c => { fit.text = c; return fit.advanceWidth <= root.maxW; })
    TextMetrics {
        id: fit
        font: root.font
    }
}
