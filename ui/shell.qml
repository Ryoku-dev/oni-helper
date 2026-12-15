//@ pragma Env QML_XHR_ALLOW_FILE_READ=1
//@ pragma AppId dev.ryoku.OniHelper
import QtQuick
import Quickshell
import Quickshell.Io
import Lithic
import Ryoku.Ui.Singletons

ShellRoot {
    id: root
    readonly property string configHome: Quickshell.env("XDG_CONFIG_HOME") || Quickshell.env("HOME") + "/.config"
    readonly property string cacheHome: Quickshell.env("XDG_CACHE_HOME") || Quickshell.env("HOME") + "/.cache"

    Component.onCompleted: Lithic.translator = s => I18n.tr(s)
    Binding {
        target: Lithic
        property: "reduceMotion"
        value: ShellSettings.get("theme.motion.reduce", false) === true
    }
    Variants {
        model: [root.configHome + "/ryoku/shell.json", root.configHome + "/ryoku/theme.json",
                root.configHome + "/ryoku/matugen.json", root.cacheHome + "/ryoku/colors.json"]
        delegate: FileView {
            required property string modelData
            path: modelData
            watchChanges: true
            printErrors: false
            onFileChanged: Lithic.reload()
        }
    }

    OniHelper {}
}
