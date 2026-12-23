pragma ComponentBehavior: Bound

import QtQuick
import Quickshell
import Quickshell.Io
import Lithic
import Ryoku.Ui.Singletons
import "look"
import "pill.js" as PillUse
import "placement.js" as Placement

// The selection pill: Oni's mark (opens the composer), up to eight pinned
// actions, ⋮ (the whole menu), a hairline, and × (hide / off here / off
// everywhere). It never takes the keyboard on its own: the page keeps its
// selection and focus. With the keyboard (Super+Shift+O) ←/→ move, 1–8 run
// a pin, Enter or Space act, ↓ or M open the menu, Esc hides.
Bubble {
    id: root
    shapePart: Look.toolbar
    // [{ id, glyph, title, list }]: list is "language" when the pin holds one
    property var pins: []
    property string language: "English"
    property string cursor: ""            // the keyboard cursor
    property bool ring: false             // drawn only for keyboard use
    property string open: ""              // "more" | "close" | pin id + ":list": its menu is unfolded
    readonly property real pad: Math.round(6 * root.s)
    // The first uses show each name beside its glyph, then only the glyphs.
    // The count lives here, in the pill's own file, so it survives a restart.
    // seen is read once per pill, so a click never reshapes it under its menu.
    property int uses: 0
    property int seen: 0
    readonly property bool labelled: root.seen < PillUse.LABELLED && root.labelMax >= Math.round(28 * root.s)
    // the room each name has: on a narrow output the names give way first
    readonly property real labelMax: {
        const n = root.pins.length + 1;
        let lists = 0;
        for (let i = 0; i < root.pins.length; i++)
            lists += root.pins[i].list ? 1 : 0;
        const bare = root.s * (32 * (n + 2) + 20 * lists + 13 + 2 * (n + 4)) + root.pad * 2;
        const room = root.parent ? root.parent.width - Math.round(24 * root.s) : 1e6;
        return Math.min(Math.round(80 * root.s), (room - bare) / n - Math.round(10 * root.s));
    }
    FileView {
        id: store
        path: (Quickshell.env("XDG_STATE_HOME") || Quickshell.env("HOME") + "/.local/state") + "/oni-helper/pill.json"
        printErrors: false
        blockLoading: true
    }
    Component.onCompleted: {
        try {
            const n = Math.floor(Number(JSON.parse(store.text() || "{}").uses));
            root.uses = n > 0 ? Math.min(PillUse.LABELLED, n) : 0;
        } catch (err) {
            root.uses = 0;
        }
        root.seen = root.uses;
    }
    onVisibleChanged: if (visible) root.seen = root.uses
    function counted(key) {
        if (!PillUse.counts(key) || root.uses >= PillUse.LABELLED)
            return;
        root.uses = PillUse.used(root.uses);
        store.setText(JSON.stringify({ uses: root.uses }));
    }
    // Oni Helper's own selection shortcut, the one packaging/shortcuts.py binds
    // to `open`. The tooltip on Ask Oni shows it, as the pill takes no keys itself.
    property var shortcut: ["Super", "Shift", "O"]
    signal mark()
    signal pin(string id)
    signal pinList(string id)
    signal more()
    signal close()
    signal hide()

    height: Math.round(44 * root.s)
    width: row.width + root.pad * 2

    // the keyboard walks these, in this order
    readonly property var order: {
        const out = ["mark"];
        for (let i = 0; i < root.pins.length; i++) {
            out.push(root.pins[i].id);
            if (root.pins[i].list)
                out.push(root.pins[i].id + ":list");
        }
        out.push("more", "close");
        return out;
    }
    function titleOf(p) {
        return p.list === "language" ? I18n.tr("Translate into %1").arg(root.language) : I18n.tr(String(p.title || p.id));
    }
    function item(key) {
        const list = key.endsWith(":list");
        const base = list ? key.slice(0, -5) : key;
        for (let i = 0; i < row.children.length; ++i) {
            const c = row.children[i];
            if (c.objectName === base)
                return list ? c.chevron : c;
        }
        return null;
    }
    // where a control sits in the pill, for the menu that unfolds from it
    function rectOf(key) {
        const it = root.item(key);
        if (!it)
            return Qt.rect(0, 0, root.width, root.height);
        const p = it.mapToItem(root, 0, 0);
        return Qt.rect(p.x, p.y, it.width, it.height);
    }
    function activate(key) {
        root.counted(key);
        if (key === "mark") root.mark();
        else if (key === "more") root.more();
        else if (key === "close") root.close();
        else if (key.endsWith(":list")) root.pinList(key.slice(0, -5));
        else if (key !== "") root.pin(key);
    }
    function step(by) {
        const i = root.order.indexOf(root.cursor);
        const next = i < 0 ? 0 : Math.max(0, Math.min(root.order.length - 1, i + by));
        root.cursor = root.order[next];
        root.ring = true;
    }
    // the pill's keys; true when one was taken
    function key(event) {
        const k = event.key;
        if (k === Qt.Key_Left || k === Qt.Key_Backtab) { root.step(-1); return true; }
        if (k === Qt.Key_Right || k === Qt.Key_Tab) { root.step(1); return true; }
        if (k === Qt.Key_Down || k === Qt.Key_M) { root.ring = true; root.cursor = "more"; root.more(); return true; }
        if (k === Qt.Key_Return || k === Qt.Key_Enter || k === Qt.Key_Space) { root.activate(root.cursor || "mark"); return true; }
        if (k === Qt.Key_Escape) { root.hide(); return true; }
        if (k >= Qt.Key_1 && k <= Qt.Key_8) {
            const n = k - Qt.Key_1;
            if (n < root.pins.length)
                root.pin(root.pins[n].id);
            return true;
        }
        return false;
    }

    // a control's name shows under it after a short rest
    property string tipKey: ""
    property string tipShown: ""
    Timer {
        id: tipWait
        interval: Look.tipDelay
        onTriggered: root.tipShown = root.tipKey
    }
    function hovering(key, on) {
        // a labelled button already says its name
        if (on && root.labelled && key !== "more" && key !== "close" && !key.endsWith(":list"))
            return;
        if (on) {
            root.tipKey = key;
            root.tipShown = "";
            tipWait.restart();
        } else if (root.tipKey === key) {
            root.tipKey = "";
            root.tipShown = "";
            tipWait.stop();
        }
    }
    onOpenChanged: {
        root.tipShown = "";
        tipWait.stop();
    }

    Row {
        id: row
        x: root.pad
        anchors.verticalCenter: parent.verticalCenter
        spacing: Math.round(2 * root.s)
        IconButton {
            objectName: "mark"
            tier: "tonal"
            label: I18n.tr("Ask Oni")
            lit: root.ring && root.cursor === "mark"
            focusShown: root.ring && root.cursor === "mark"
            width: root.labelled ? Math.round(33 * root.s) + markName.width + Math.round(10 * root.s) : height
            onClicked: { root.counted("mark"); root.mark(); }
            onHoveredChanged: root.hovering("mark", hovered)
            OniMark {
                x: root.labelled ? Math.round(6 * root.s) : (parent.width - width) / 2
                anchors.verticalCenter: parent.verticalCenter
                size: Math.round(21 * root.s)
                ink: Look.brandInk
            }
            PillLabel {
                id: markName
                visible: root.labelled
                x: Math.round(33 * root.s)
                full: I18n.tr("Ask Oni")
                maxW: root.labelMax
            }
        }
        Item { width: Math.round(4 * root.s); height: 1 }
        Repeater {
            model: root.pins
            delegate: Row {
                id: pinRow
                required property var modelData
                readonly property Item chevron: lister.visible ? lister : null
                objectName: pinRow.modelData.id
                spacing: 0
                IconButton {
                    glyph: pinRow.modelData.glyph || "bolt"
                    label: root.titleOf(pinRow.modelData)
                    lit: root.ring && root.cursor === pinRow.modelData.id
                    focusShown: root.ring && root.cursor === pinRow.modelData.id
                    cutTopRight: pinRow.modelData.list ? Lithic.style.corner.splitInner : cut
                    cutBottomRight: cutTopRight
                    glyphCenter: root.labelled ? Math.round(16 * root.s) : -1
                    width: root.labelled ? Math.round(32 * root.s) + pinName.width + Math.round(10 * root.s) : height
                    onClicked: { root.counted("pin"); root.pin(pinRow.modelData.id); }
                    onHoveredChanged: root.hovering(pinRow.modelData.id, hovered)
                    PillLabel {
                        id: pinName
                        visible: root.labelled
                        x: Math.round(32 * root.s)
                        full: root.titleOf(pinRow.modelData)
                        maxW: root.labelMax
                    }
                }
                IconButton {
                    id: lister
                    visible: !!pinRow.modelData.list
                    width: Math.round(20 * root.s)
                    glyph: "expand_more"
                    glyphSize: 16
                    label: I18n.tr("Choose a language")
                    cutTopLeft: Lithic.style.corner.splitInner
                    cutBottomLeft: cutTopLeft
                    lit: root.ring && root.cursor === pinRow.modelData.id + ":list"
                    focusShown: lit
                    chosen: root.open === pinRow.modelData.id + ":list"
                    onClicked: { root.counted("list"); root.pinList(pinRow.modelData.id); }
                    onHoveredChanged: root.hovering(pinRow.modelData.id + ":list", hovered)
                }
            }
        }
        IconButton {
            objectName: "more"
            glyph: "more_vert"
            label: I18n.tr("More actions")
            chosen: root.open === "more"
            lit: root.ring && root.cursor === "more"
            focusShown: root.ring && root.cursor === "more"
            onClicked: { root.counted("more"); root.more(); }
            onHoveredChanged: root.hovering("more", hovered)
        }
        Item {
            width: Math.round(9 * root.s)
            height: Math.round(32 * root.s)
            Rule { vertical: true; anchors.centerIn: parent; height: Math.round(16 * root.s) }
        }
        IconButton {
            objectName: "close"
            glyph: "close"
            tier: "danger"
            glyphSize: 17
            // The first row of the menu it opens, so × never reads as a disconnect.
            label: I18n.tr("Hide this time")
            lit: (root.ring && root.cursor === "close") || root.open === "close"
            focusShown: root.ring && root.cursor === "close"
            onClicked: root.close()
            onHoveredChanged: root.hovering("close", hovered)
        }
    }

    Tip {
        id: tip
        visible: root.tipShown !== "" && root.open === ""
        readonly property rect at: root.tipShown !== "" ? root.rectOf(root.tipShown) : Qt.rect(0, 0, 0, 0)
        readonly property int digit: {
            for (let i = 0; i < root.pins.length; i++) {
                if (root.pins[i].id === root.tipShown)
                    return i + 1;
            }
            return 0;
        }
        // Keep the full action name on screen even at an output edge.
        readonly property var place: visible && root.parent ? Placement.menu(
            Qt.rect(root.x, root.y, root.width, root.height),
            root.x + tip.at.x + (tip.at.width - tip.width) / 2, null,
            tip.width, tip.height, root.parent.width, root.parent.height, root.s) : null
        x: tip.place ? Math.round(tip.place.x - root.x) : 0
        y: tip.place ? Math.round(tip.place.y - root.y) : 0
        text: {
            const k = root.tipShown;
            if (k === "mark") return I18n.tr("Ask Oni");
            if (k === "more") return I18n.tr("More actions");
            if (k === "close") return I18n.tr("Hide this time");
            if (k.endsWith(":list")) return I18n.tr("Choose a language");
            for (let i = 0; i < root.pins.length; i++) {
                if (root.pins[i].id === k)
                    return root.titleOf(root.pins[i]);
            }
            return "";
        }
        keys: tip.digit > 0 ? [String(tip.digit)] : root.tipShown === "mark" ? root.shortcut : []
    }
}
