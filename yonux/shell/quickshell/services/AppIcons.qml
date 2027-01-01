pragma Singleton
pragma ComponentBehavior: Bound
import QtQuick
import Quickshell
import Quickshell.Io

Singleton {
    id: root

    property var files: ({})
    property bool requested: false
    readonly property string dataHome: Quickshell.env("XDG_DATA_HOME") || `${Quickshell.env("HOME")}/.local/share`
    readonly property var dataDirs: (Quickshell.env("XDG_DATA_DIRS") || "/usr/local/share:/usr/share").split(":")

    function refresh(): void {
        if (requested)
            debounce.restart();
    }

    function requestFiles(): void {
        if (!requested) {
            requested = true;
            refresh();
        }
    }

    function resolve(value: string): string {
        if (!value || value.startsWith("/"))
            return value;
        if (value.startsWith("file:///"))
            return decodeURIComponent(value.slice("file://".length));
        if (value.startsWith("image://icon/")) {
            const [name, path] = value.slice("image://icon/".length).split("?path=");
            if (name.startsWith("/"))
                return name;
            if (path && !Quickshell.hasThemeIcon(name))
                return `${path}/${name.split("/").pop()}`;
            value = name;
        } else if (value.includes("://")) {
            return value;
        }
        if (Quickshell.hasThemeIcon(value))
            return value;
        if (!requested)
            Qt.callLater(root.requestFiles);
        const path = files[value.replace(/\.(png|svgz?|xpm)$/i, "")];
        return typeof path === "string" ? path : "";
    }

    function desktopIcon(id: string, title: string): string {
        const entry = (id && DesktopEntries.heuristicLookup(id)) || (title && DesktopEntries.heuristicLookup(title));
        if (entry)
            return entry.icon;
        const key = (title || id).toLowerCase();
        return DesktopEntries.applications.values.find(app => app.name.toLowerCase() === key)?.icon ?? "";
    }

    // A package can publish its desktop file before the icon or theme cache.
    Connections {
        target: DesktopEntries.applications
        function onValuesChanged(): void { root.refresh(); }
    }

    Instantiator {
        model: [root.dataHome, ...root.dataDirs]
        delegate: FileView {
            required property string modelData
            path: `${modelData}/icons/hicolor/icon-theme.cache`
            preload: false
            watchChanges: true
            printErrors: false
            onFileChanged: root.refresh()
        }
    }

    Timer {
        id: debounce
        interval: 180
        onTriggered: {
            if (lookup.running)
                restart();
            else
                lookup.running = true;
        }
    }

    Process {
        id: lookup
        command: ["yonux-ipc", "icons"]
        stdout: StdioCollector {
            onStreamFinished: {
                if (!text.trim())
                    return;
                root.files = JSON.parse(text);
            }
        }
    }
}
