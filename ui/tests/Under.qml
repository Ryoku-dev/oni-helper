import QtQuick
import Quickshell

// The app under the job window: it says when it is pressed, scrolled or typed in.
ShellRoot {
    FloatingWindow {
        implicitWidth: 1280
        implicitHeight: 720
        color: "#3a4a5a"
        Item {
            anchors.fill: parent
            focus: true
            Keys.onPressed: event => console.log("Under key", event.key)
            MouseArea {
                anchors.fill: parent
                onPressed: console.log("Under click")
                onWheel: console.log("Under wheel")
            }
        }
    }
}
