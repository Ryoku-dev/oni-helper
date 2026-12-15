pragma Singleton

import QtQuick
import Quickshell
import Lithic

// Oni Helper in the desktop's design (theme.design), followed live. The style
// file gives every corner and colour by part; this keeps how a floating plane
// is set off from the page under it, the type's manner and the motion. The
// palette stays the reader's own (Ryoku's or the wallpaper's, light or dark).
//   lithic    a stone4 slip ruled by a vein hairline, cut corners, tracked mono
//             micro labels, short chisel moves, no overshoot
//   material  a tonal container with no outline, pills, the primary on a tonal
//             container, springs that pass their mark a little
//   adwaita   a near-white (or lifted) popover with a faint border, rounded,
//             calm ease-out, a small overshoot on arrival only
//   fluent    a faintly tinted layer with a thin outline, small corners, the
//             decelerate curve, no overshoot
// Sizes are reference px; every surface multiplies them by the output's UI
// scale (the nearest lithicScale, which the host window sets).
Singleton {
    id: look

    readonly property string design: Lithic.design
    readonly property bool lithic: look.design === "lithic"
    readonly property bool material: look.design === "material"
    readonly property bool adwaita: look.design === "adwaita"
    readonly property bool fluent: look.design === "fluent"
    readonly property bool dark: Lithic.dark
    readonly property bool still: Lithic.reduceMotion

    // ── colour: each is a paint the style file names, so the style picks the
    // role and the palette stays the reader's own. The one action that sends
    // data wears the style's action colour
    readonly property color accent: Lithic.gold
    readonly property color onAccent: Lithic.onGold
    // ── planes: every helper surface floats over somebody else's page. The
    // pill, menus and lists are menus; the composer, answer and dictionary dialogs
    readonly property color menu: Lithic.paint("menu")
    readonly property color menuStroke: Lithic.paint("menuStroke")
    readonly property color bubble: Lithic.paint("dialog")
    // a hairline only where the style gives the edge a colour
    function edge(stroke) { return Qt.color(stroke).a > 0 ? 1 : 0 }
    // each design's own lift, two layers at most
    readonly property var shadows: look.material ? [{ y: 3, blur: 12, spread: 1, a: look.dark ? 0.55 : 0.16 }, { y: 1, blur: 3, spread: 0, a: look.dark ? 0.5 : 0.2 }]
        : look.adwaita ? [{ y: 4, blur: 20, spread: 1, a: look.dark ? 0.6 : 0.13 }, { y: 1, blur: 3, spread: 1, a: look.dark ? 0.4 : 0.08 }]
        : look.fluent ? [{ y: 8, blur: 26, spread: 0, a: look.dark ? 0.62 : 0.18 }, { y: 1, blur: 3, spread: 0, a: look.dark ? 0.3 : 0.08 }]
        : [{ y: 10, blur: 28, spread: -2, a: look.dark ? 0.65 : 0.22 }]
    // the room a surface keeps round itself for its shadow (reference px)
    readonly property real bleed: 30

    // a field (input) inside a bubble
    readonly property color well: Lithic.paint("field")
    readonly property color wellStroke: Lithic.paint("fieldStroke")
    readonly property color wellFocus: Lithic.paint("fieldFocus")

    // a card set into a dialog: the quote, a sense, code, the deck. Two planes
    // that touch never share a role: where the style's card is the dialog's own
    // tone and has no line, it takes the field's tone instead
    readonly property color inset: Qt.colorEqual(Lithic.paint("card"), look.bubble) && Qt.color(Lithic.paint("cardStroke")).a === 0
        ? Lithic.paint("field") : Lithic.paint("card")
    readonly property color insetStroke: Lithic.paint("cardStroke")

    // rows and buttons: the style's own state layers of the ink
    readonly property color hover: Lithic.stateFill("transparent", Lithic.fg, true, false)
    readonly property color press: Lithic.stateFill("transparent", Lithic.fg, false, true)
    // the row under the pointer or keyboard cursor
    readonly property color cursorRow: look.hover
    readonly property color cursorInk: Lithic.paint("rowInk")
    // the one tonal action (the Oni mark, a chosen chip)
    readonly property color tonal: Lithic.paint("buttonTonal")
    readonly property color tonalInk: Lithic.paint("buttonTonalInk")
    // a pinned glyph, a chosen check
    readonly property color pinInk: Lithic.goldInk
    readonly property color markInk: Lithic.goldInk
    readonly property color rule: Lithic.vein
    readonly property color cap: Lithic.paint("key")
    readonly property color capStroke: Lithic.paint("keyStroke")
    readonly property color danger: Lithic.jasper

    // ── the answer's layers: the deck at the window's foot and code are cards
    // set into it, the person's own words on the design's tonal container
    readonly property color deck: look.inset
    readonly property color deckStroke: look.insetStroke
    // the deck's own lift where the design lifts things (dark only: in the
    // light a lower tone already sets it apart)
    readonly property var deckShadow: look.dark && !look.lithic ? { y: 2, blur: 10, a: 0.35 } : null
    readonly property color userFill: look.tonal
    readonly property color userInk: look.tonalInk
    readonly property color codeWell: look.inset
    readonly property color codeWellStroke: look.insetStroke
    readonly property color codeHead: look.hover
    readonly property color codeInk: Lithic.fg
    // never fully opaque: inside a layer an opaque span would draw black
    readonly property color inlineCode: Lithic.alpha(Lithic.mix(look.bubble, Lithic.fg, Lithic.style.alpha.hoverInk), 0.99)
    readonly property color tableHead: look.hover
    readonly property color tableStroke: Lithic.vein
    readonly property color tableFill: "transparent"
    // the accent used as ink: links, bullets, code's calls
    readonly property color linkInk: Lithic.goldInk
    readonly property color bulletInk: Lithic.alpha(look.linkInk, 0.9)
    readonly property color doneInk: Lithic.jade
    readonly property var syntax: ({ kw: String(Lithic.lapis), str: String(Lithic.jade), num: String(Lithic.amber), com: String(Lithic.fg3), fn: String(look.linkInk) })
    readonly property color brandFill: look.tonal
    readonly property color brandInk: look.tonalInk

    // ── shape: every shape names a part of the style files (docs/lithic/styles.md),
    // which gives Lithic its cut and the others their radius
    readonly property bool rounded: Lithic.style.shape === "round"
    // a part's corner in px at a drawn size: the cut, or a radius never past a pill
    function corner(part, w, h, s) { return Lithic.partCorner(part, w / s, h / s) * s }
    // a bar floating over the page: Material draws it as a pill. A library from before the
    // toolbar corner has only the menu's
    readonly property string toolbar: Lithic.style.corner.toolbar !== undefined ? "toolbar" : "menu"

    // ── type
    readonly property string sans: Lithic.font.sans
    readonly property string mono: Lithic.font.mono
    readonly property string icons: look.lithic ? "Material Symbols Sharp"
        : look.fluent ? "Material Symbols Outlined" : "Material Symbols Rounded"
    readonly property int iconWeight: look.material ? 500 : look.fluent ? 300 : 400
    readonly property bool fillChosen: look.material || look.adwaita
    readonly property bool monoMicro: look.lithic
    readonly property real tracking: look.lithic ? 1.2 : 0

    // ── motion (ms before Lithic.duration; reduced motion collapses all to 0)
    function dur(ms) { return Lithic.duration(ms) }
    // effects: colour and opacity never bounce
    readonly property int hoverInMs: LithicTokens.motion.hoverIn      // 160
    readonly property int hoverOutMs: LithicTokens.motion.hoverOut    // 100
    readonly property int pressMs: LithicTokens.motion.press          // 90
    readonly property int tipDelay: LithicTokens.motion.tooltipDelay  // 600
    // the pill's arrival and leaving
    readonly property bool pillSprings: look.material || look.adwaita
    readonly property int pillInMs: look.fluent ? 167 : 160
    readonly property var pillInCurve: look.fluent ? [0, 0, 0, 1] : [0.2, 0, 0, 1]
    readonly property int pillOpacityMs: look.fluent ? 83 : 120
    readonly property int pillOutMs: 100
    readonly property var pillOutCurve: look.fluent ? [0.7, 0, 1, 0.5] : [0.3, 0, 0.8, 0.15]
    // a menu unfolding from its trigger's edge (Lithic's dropdown)
    readonly property int menuOpenMs: look.adwaita ? 380 : look.fluent ? 250 : 440
    readonly property int menuCloseMs: look.adwaita ? 300 : look.fluent ? 200 : 380
    readonly property int subOpenMs: look.fluent ? 200 : 300
    readonly property int subCloseMs: look.fluent ? 160 : 240
    readonly property var menuOpenCurve: look.fluent ? [0, 0, 0, 1] : LithicTokens.motion.curveOpen
    readonly property var menuCloseCurve: look.fluent ? [0.7, 0, 1, 0.5] : LithicTokens.motion.curveClose
    readonly property bool menuBends: !look.fluent
    // the anchored unfold (Lithic's morph) per design
    readonly property int unfoldMs: look.material ? 500 : look.adwaita ? 380 : look.fluent ? 330 : 420
    readonly property int foldMs: look.material ? 300 : look.adwaita ? 260 : look.fluent ? 220 : 280
    readonly property var unfoldCurve: look.material ? [0.38, 1.21, 0.22, 1]
        : look.adwaita ? [0.3, 1.08, 0.5, 1]
        : look.fluent ? [0, 0, 0, 1]
        : LithicTokens.motion.curveMorph
    readonly property var foldCurve: look.fluent ? [0.7, 0, 1, 0.5] : [0.3, 0, 0.8, 0.15]
    readonly property real bow: look.fluent ? 0 : look.lithic ? LithicTokens.size.morphBow : 12
    // a size that changes in place (the window while it writes, the quote opening)
    readonly property bool sizeSprings: look.material || look.adwaita
    readonly property int sizeMs: look.fluent ? 250 : 240
    readonly property var sizeCurve: look.fluent ? [0, 0, 0, 1] : LithicTokens.motion.curveMorph
    readonly property int pinMs: look.fluent ? 120 : 160
    // the small spatial marks: M3E springs as Qt SpringAnimation values matched
    // to the discrete poles (ζ .6 k 800 fast, ζ .8 k 380 default)
    readonly property var springFast: ({ spring: 9.71, damping: 0.419, epsilon: 0.002 })
    readonly property var springDefault: ({ spring: 4.748, damping: 0.393, epsilon: 0.002 })
    readonly property bool overshoot: look.material || look.adwaita
}
