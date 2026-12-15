import QtQuick
import Quickshell
import Quickshell.Io

// The daemon owns the current selection and every running action. Its first
// frame on each connection also recovers the UI after a Quickshell reload.
Scope {
    id: root
    signal frame(var data)
    signal disconnected()
    property int serial: 0
    property var pending: ({})

    function call(method, args, callback) {
        if (!bridge.running) {
            callback(false, null, "Oni Helper is reconnecting.");
            return;
        }
        const id = ++root.serial;
        root.pending[id] = callback;
        bridge.write(JSON.stringify({ id, method: "oni.helper." + method, args }) + "\n");
    }
    function receive(line) {
        let data;
        try {
            data = JSON.parse(line);
        } catch (err) {
            console.warn("Oni Helper received an unreadable message.");
            return;
        }
        if (!data || typeof data !== "object") return;
        if (data.frame) {
            root.frame(data.frame);
            return;
        }
        const callback = root.pending[data.id];
        if (!callback) return;
        delete root.pending[data.id];
        callback(data.ok === true, data.value, data.error || "");
    }

    Process {
        id: bridge
        command: ["oni-helper", "ui"]
        stdinEnabled: true
        running: true
        stdout: SplitParser { onRead: line => root.receive(line) }
        onExited: {
            root.pending = {};
            root.disconnected();
            reconnect.restart();
        }
    }
    Timer {
        id: reconnect
        interval: 1500
        onTriggered: bridge.running = true
    }
}
