pragma ComponentBehavior: Bound
import QtQuick
import Quickshell.Io
import qs.services
import qs.theme

ShellImage {
    id: root

    required property string iconSource
    property string appId: ""
    property string appTitle: ""
    property int fileRevision: 0

    readonly property string primary: AppIcons.resolve(iconSource)
    readonly property string alternative: (appId || appTitle) && (!primary || failed)
        ? AppIcons.resolve(AppIcons.desktopIcon(appId, appTitle)) : ""
    readonly property string resolved: primary || alternative

    fallbackIcon.name: backup.active ? "" : Icons.apps
    cache: !resolved.startsWith("/")
    source: {
        if (!resolved.startsWith("/"))
            return resolved;
        const path = resolved.split("/").map(part => encodeURIComponent(part)).join("/");
        return `file://${path}?v=${fileRevision}`;
    }

    Loader {
        id: backup
        anchors.fill: parent
        active: root.failed && root.primary !== "" && root.alternative !== "" && root.primary !== root.alternative
        sourceComponent: ShellImage {
            source: root.alternative
            fallbackIcon.name: Icons.apps
            cache: false
        }
    }

    FileView {
        path: root.resolved.startsWith("/") ? root.resolved : ""
        preload: false
        watchChanges: path !== ""
        printErrors: false
        onFileChanged: root.fileRevision++
    }
}
