pragma ComponentBehavior: Bound

import QtQuick
import Quickshell
import Quickshell.Io
import Ryoku.Ui.Singletons
import "helper"

// Keep the transport alive while idle. Create the overlay only for a visible
// surface, then release it once all its exit animations have finished.
Scope {
    id: oni

    property var frame: ({})
    readonly property alias overlay: host.item
    property var deferredFrame: null
    readonly property bool on: oni.frame.on === true
    readonly property string surface: String(oni.frame.surface || "none")
    readonly property var anchor: oni.frame.anchor || null
    readonly property var selection: oni.frame.selection || ({})
    readonly property string mode: oni.selection.mode === "write" ? "write" : "read"
    readonly property var pages: oni.frame.pages || []
    readonly property int pageIndex: Math.max(0, Math.min(Number(oni.frame.page || 0), oni.pages.length - 1))
    readonly property var page: oni.pages.length ? oni.pages[oni.pageIndex] : null
    readonly property var actions: oni.frame.actions || []
    readonly property var languages: oni.frame.languages && oni.frame.languages.length ? oni.frame.languages : ["English"]
    readonly property var status: oni.frame.status || ({ ready: true })
    readonly property var speak: oni.frame.speak || ({ state: "idle" })
    readonly property var models: oni.frame.models || []
    readonly property string model: String(oni.frame.model || "")

    // what outlives one window: kept here, the window reads it
    property var drafts: ({})
    property string lastQuestion: ""
    property real winWidth: 0
    property real winHeight: 0
    property string tone: "professional"

    // the window is up while anything shows or folds away
    property bool up: false
    property int seq: -1
    property bool probing: false
    HelperConnection {
        id: connection
        onFrame: data => oni.take(data)
        onDisconnected: oni.take(null)
    }

    function call(method, args, cb) {
        connection.call(method, args || {}, (ok, value, error) => {
            if (!ok && error && !cb)
                oni.say(String(error));
            if (cb)
                cb(ok, value, error);
        });
    }
    // a call that ends the helper: the dismiss waits for its answer, since a
    // dismiss beside it would clear the selection or the answer it works on.
    // Here, not on the window, which may be gone by then.
    function finish(method, args) {
        const seq = oni.seq;
        oni.call(method, args, (ok, value, error) => {
            if (oni.seq !== seq) return;
            if (!ok && error)
                oni.say(String(error));
            oni.call("dismiss", {}, () => {});   // refused once the call turned the helper off
        });
    }
    // a one-line note on a placard (the window shows it)
    property string said: ""
    property bool saidUndo: false
    property int saidSeq: 0
    function say(text, undo) {
        oni.said = text;
        oni.saidUndo = !!undo;
        oni.saidSeq++;
        oni.up = true;
    }
    // the last surface the window showed and closed: a later frame of the
    // same surface (a reading that stopped, a page that changed) does not
    // bring it back
    property int doneSeq: -1
    property string lastNotice: ""
    property bool primed: false

    function take(data) {
        const f = data && typeof data === "object" ? data : { on: false };
        if (f.on !== true) {
            oni.drop();
            oni.frame = f;
            return;
        }
        const seq = Number(f.seq || 0);
        const fresh = seq !== oni.seq;
        oni.seq = seq;
        // a placard for each notice: a new count, or new words
        const notice = String(f.notice || "");
        const mark = f.noticeSeq !== undefined ? "#" + f.noticeSeq : notice;
        if (!oni.primed) {
            oni.primed = true;
            oni.lastNotice = mark;
        } else if (mark !== oni.lastNotice) {
            oni.lastNotice = mark;
            if (notice !== "") oni.say(notice, f.undo === true);
        }
        // A dismiss clears the daemon's pages immediately. Keep the painted
        // frame until the exit ends, even if the stream delivers a late update.
        if (f.anchor && f.anchor.kind === "probe" && (fresh || oni.probing) && f.surface !== "none") {
            oni.deferredFrame = f;
            if (!oni.probing) probe.start();
            oni.probing = true;
            return;
        }
        if (oni.probing) {
            probe.stop();
            oni.probing = false;
        }
        if (oni.overlay && f.surface === "none")
            oni.overlay.daemonClosed();
        if (oni.overlay && oni.overlay.closing && seq === oni.overlay.seenSeq) {
            oni.deferredFrame = f;
            return;
        }
        oni.deferredFrame = null;
        oni.frame = f;
        if (f.surface !== "none" && seq !== oni.doneSeq)
            oni.up = true;
    }
    // everything goes at once (Oni Helper turned off)
    function drop() {
        probe.stop();
        oni.deferredFrame = null;
        oni.probing = false;
        oni.up = false;
        oni.seq = -1;
        oni.doneSeq = -1;
        oni.primed = false;
        oni.said = "";
        oni.drafts = {};
        oni.lastQuestion = "";
    }

    // the model chip: the models as the daemon sends it, in groups
    readonly property var modelGroups: {
        const names = { auto: "", chosen: I18n.tr("Your models"), light: I18n.tr("Light"), standard: I18n.tr("Standard"), strong: I18n.tr("Strong") };
        const tints = ["lapis", "amber", "jasper", "jade"];
        const groups = [];
        const index = {};
        const list = oni.models.length ? oni.models : [{ id: "", name: I18n.tr("Auto"), group: "auto" }];
        for (let i = 0; i < list.length; i++) {
            const m = list[i];
            const g = String(m.group || "");
            if (index[g] === undefined) {
                index[g] = groups.length;
                groups.push({ title: names[g] !== undefined ? names[g] : "", rows: [] });
            }
            const name = String(m.name || m.id || "");
            groups[index[g]].rows.push({
                id: String(m.id || ""),
                name: name,
                note: String(m.note || (g === "auto" ? I18n.tr("Picks a model for each question") : "")),
                provider: g === "auto" ? "" : String(m.provider || ""),
                vision: m.vision === true,
                tools: m.tools === true,
                local: m.local === true,
                oni: g === "auto",
                letter: name.charAt(0).toUpperCase(),
                tint: tints[(name.charCodeAt(0) || 0) % tints.length],
                chosen: String(m.id || "") === oni.model
            });
        }
        return groups;
    }
    readonly property var modelNow: {
        for (let g = 0; g < oni.modelGroups.length; g++)
            for (let r = 0; r < oni.modelGroups[g].rows.length; r++)
                if (oni.modelGroups[g].rows[r].id === oni.model) return oni.modelGroups[g].rows[r];
        return { id: "", name: I18n.tr("Auto"), oni: true, letter: "" };
    }

    // window size and tone, remembered across windows and sessions
    function remember(w, h) {
        oni.winWidth = w;
        oni.winHeight = h;
        rememberLater.restart();
    }
    function rememberTone(t) {
        oni.tone = t;
        rememberLater.restart();
    }
    FileView {
        id: view
        path: (Quickshell.env("XDG_STATE_HOME") || Quickshell.env("HOME") + "/.local/state") + "/oni-helper/view.json"
        printErrors: false
        blockLoading: true
    }
    Timer {
        id: rememberLater
        interval: 150
        onTriggered: view.setText(JSON.stringify({ width: Math.round(oni.winWidth), height: Math.round(oni.winHeight), tone: oni.tone }))
    }
    Component.onCompleted: {
        try {
            const v = JSON.parse(view.text() || "{}");
            if (v.width > 0) oni.winWidth = Number(v.width);
            if (v.height > 0) oni.winHeight = Number(v.height);
            if (v.tone) oni.tone = String(v.tone);
        } catch (err) {
            console.warn("Could not read Oni Helper window preferences.");
        }
    }

    // the compositor cannot say where the pointer is: the first output the
    // pointer enters tells it
    OniPointerProbe {
        id: probe
        onFinished: (screen, x, y) => {
            // the daemon re-anchors and publishes again; with nothing found
            // the surface opens on the focused output
            if (screen)
                oni.call("pointer", { output: screen.name, x: Math.round(x), y: Math.round(y) });
            else {
                oni.probing = false;
                oni.take(oni.deferredFrame);
            }
        }
    }

    LazyLoader {
        id: host
        active: oni.up
        HelperHost {
            helper: oni
            onFinished: {
                oni.doneSeq = Number(oni.frame.seq || 0);
                oni.up = false;
                if (!oni.probing && oni.deferredFrame) {
                    oni.frame = oni.deferredFrame;
                    oni.deferredFrame = null;
                }
            }
        }
    }
}
