pragma ComponentBehavior: Bound
import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import qs.theme
import qs.components
import qs.services

Overlay {
    id: root
    name: "clipboard"
    dim: false

    property bool confirmingWipe: false
    property string copyToken: ""
    property int pendingIndex: -1

    readonly property var filteredEntries: Search.filter(ClipboardHistory.entries, searchField.text, entry => ({
                primary: entry.preview,
                secondary: [entry.mime, entry.format]
            }), (a, b) => a.sourceIndex - b.sourceIndex)

    onOpened: {
        confirmingWipe = false;
        copyToken = "";
        pendingIndex = -1;
        navigation.reset();
        ClipboardHistory.refresh();
        searchField.forceActiveFocus();
    }
    onHidden: {
        searchField.text = "";
        confirmingWipe = false;
        copyToken = "";
    }
    onFilteredEntriesChanged: {
        if (pendingIndex >= 0) {
            navigation.currentIndex = Math.min(pendingIndex, filteredEntries.length - 1);
            pendingIndex = -1;
        } else {
            navigation.reset();
        }
    }

    function copyEntry(entry: var): void {
        if (ClipboardHistory.busy || ClipboardHistory.loading)
            return;
        copyToken = OverlayManager.token("clipboard-copy");
        ClipboardHistory.copy(entry.id, entry.mime, copyToken);
    }

    function deleteEntry(entry: var, index: int): void {
        if (ClipboardHistory.busy || ClipboardHistory.loading)
            return;
        pendingIndex = index;
        ClipboardHistory.remove(entry.id);
    }

    Connections {
        target: ClipboardHistory
        function onCopySucceeded(requester: string): void {
            if (requester === root.copyToken && requester !== "") {
                root.copyToken = "";
                root.close();
            }
        }
    }

    KeyboardNavigation {
        id: navigation
        enabled: root.open
        navigationEnabled: !ClipboardHistory.busy && !root.confirmingWipe
        count: root.filteredEntries.length
        onActivated: index => root.copyEntry(root.filteredEntries[index])
    }

    ColumnLayout {
        width: Math.min(Screen.width * 0.3, 550)
        height: Math.min(Screen.height * 0.5, 600)
        spacing: Theme.spacing.md

        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.spacing.sm

            TextField {
                id: searchField
                Layout.fillWidth: true
                Layout.preferredHeight: 48
                enabled: !ClipboardHistory.busy && !root.confirmingWipe

                placeholderText: "Search clipboard..."
                placeholderTextColor: Theme.colors.placeholder
                renderType: Text.QtRendering
                font.family: Theme.font.family
                font.hintingPreference: Font.PreferFullHinting
                font.pixelSize: Theme.font.body.large
                color: Theme.colors.fg
                leftPadding: 48
                rightPadding: Theme.spacing.lg

                background: Rectangle {
                    radius: Theme.radius.md
                    color: Theme.colors.field
                    border.color: searchField.activeFocus ? Theme.colors.active : Theme.colors.border
                    border.width: 1
                }

                ShellIcon {
                    anchors.left: parent.left
                    anchors.leftMargin: Theme.spacing.lg
                    anchors.verticalCenter: parent.verticalCenter
                    icon.name: Icons.search
                    icon.size: 20
                    icon.color: searchField.activeFocus ? Theme.colors.active : Theme.colors.fgMuted
                }

                Keys.forwardTo: [navigation]
            }

            ShellButton {
                Layout.preferredWidth: 40
                Layout.preferredHeight: 40
                type: ShellButton.Ghost
                icon.name: Icons.clearAll
                icon.size: 20
                enabled: ClipboardHistory.entries.length > 0 && !ClipboardHistory.busy && !ClipboardHistory.loading
                onClicked: {
                    root.confirmingWipe = true;
                    wipeConfirm.forceActiveFocus();
                }
            }
        }

        Rectangle {
            id: wipeConfirm
            visible: root.confirmingWipe
            Layout.fillWidth: true
            Layout.preferredHeight: 48
            radius: Theme.radius.md
            color: Theme.colors.field
            border.color: Theme.colors.alert
            border.width: 1

            Keys.onEscapePressed: event => {
                event.accepted = true;
                root.confirmingWipe = false;
                searchField.forceActiveFocus();
            }

            RowLayout {
                anchors.fill: parent
                anchors.margins: Theme.spacing.sm
                spacing: Theme.spacing.sm

                UIText {
                    Layout.fillWidth: true
                    text: "Clear all clipboard history?"
                    color: Theme.colors.fg
                    font.pixelSize: Theme.font.body.medium
                }
                ShellButton {
                    text: "Cancel"
                    type: ShellButton.Ghost
                    onClicked: {
                        root.confirmingWipe = false;
                        searchField.forceActiveFocus();
                    }
                }
                ShellButton {
                    text: "Clear"
                    active: true
                    onClicked: {
                        root.confirmingWipe = false;
                        searchField.forceActiveFocus();
                        ClipboardHistory.wipe();
                    }
                }
            }
        }

        Item {
            Layout.fillWidth: true
            Layout.fillHeight: true

            ListView {
                id: clipboardList
                anchors.fill: parent
                visible: root.filteredEntries.length > 0
                model: root.filteredEntries
                clip: true
                spacing: Theme.spacing.xs
                currentIndex: navigation.currentIndex

                onCurrentIndexChanged: if (currentIndex >= 0)
                    positionViewAtIndex(currentIndex, ListView.Contain)

                delegate: ItemDelegate {
                    id: delegateRoot
                    required property var modelData
                    required property int index
                    readonly property bool selected: index === navigation.currentIndex
                    readonly property string thumbnail: ClipboardHistory.thumbnailPath(modelData)

                    width: ListView.view.width
                    height: 68
                    enabled: !ClipboardHistory.busy
                    focusPolicy: Qt.NoFocus
                    leftPadding: Theme.spacing.sm
                    rightPadding: Theme.spacing.sm
                    topPadding: Theme.spacing.xs
                    bottomPadding: Theme.spacing.xs

                    Component.onCompleted: ClipboardHistory.ensureThumbnail(modelData)
                    onModelDataChanged: ClipboardHistory.ensureThumbnail(modelData)

                    HoverHandler {
                        cursorShape: Qt.PointingHandCursor
                    }

                    contentItem: RowLayout {
                        spacing: Theme.spacing.md

                        Item {
                            visible: delegateRoot.modelData.image
                            Layout.preferredWidth: 72
                            Layout.preferredHeight: 48
                            Layout.alignment: Qt.AlignVCenter

                            Rectangle {
                                anchors.fill: parent
                                radius: Theme.radius.sm
                                color: Theme.colors.field
                            }

                            Image {
                                anchors.fill: parent
                                visible: delegateRoot.thumbnail !== ""
                                source: visible ? `file://${delegateRoot.thumbnail}` : ""
                                asynchronous: true
                                cache: false
                                sourceSize.width: 144
                                sourceSize.height: 96
                                fillMode: Image.PreserveAspectCrop
                            }

                            ShellIcon {
                                anchors.centerIn: parent
                                visible: delegateRoot.thumbnail === ""
                                icon.name: Icons.image
                                icon.size: 24
                                icon.color: Theme.colors.fgMuted
                            }
                        }

                        ShellIcon {
                            visible: !delegateRoot.modelData.image
                            Layout.preferredWidth: 24
                            Layout.preferredHeight: 24
                            Layout.alignment: Qt.AlignVCenter
                            icon.name: Icons.copy
                            icon.size: 22
                            icon.color: delegateRoot.selected || delegateRoot.hovered ? Theme.colors.active : Theme.colors.fgMuted
                        }

                        ColumnLayout {
                            Layout.fillWidth: true
                            Layout.alignment: Qt.AlignVCenter
                            spacing: Theme.spacing.xs

                            UIText {
                                Layout.fillWidth: true
                                text: delegateRoot.modelData.image ? `Image · ${(delegateRoot.modelData.format || delegateRoot.modelData.mime || "unknown").toUpperCase()}` : delegateRoot.modelData.preview
                                color: delegateRoot.selected || delegateRoot.hovered ? Theme.colors.active : Theme.colors.fg
                                font.pixelSize: Theme.font.body.medium
                                maximumLineCount: delegateRoot.modelData.image ? 1 : 2
                                wrapMode: Text.Wrap
                                elide: Text.ElideRight
                            }

                            UIText {
                                Layout.fillWidth: true
                                visible: text !== ""
                                text: delegateRoot.modelData.image ? delegateRoot.modelData.preview : delegateRoot.modelData.mime
                                color: Theme.colors.fgMuted
                                font.pixelSize: Theme.font.label.small
                                elide: Text.ElideRight
                            }
                        }

                        ShellButton {
                            Layout.preferredWidth: 34
                            Layout.preferredHeight: 34
                            Layout.alignment: Qt.AlignVCenter
                            type: ShellButton.Muted
                            icon.name: Icons.trash
                            icon.size: 18
                            enabled: !ClipboardHistory.busy
                            onClicked: mouse => {
                                mouse.accepted = true;
                                root.deleteEntry(delegateRoot.modelData, delegateRoot.index);
                            }
                        }
                    }

                    background: Rectangle {
                        radius: Theme.radius.md
                        color: delegateRoot.selected || delegateRoot.hovered ? Theme.colors.controlHoverFill : "transparent"
                    }

                    onClicked: root.copyEntry(modelData)
                }
            }

            Column {
                anchors.centerIn: parent
                visible: root.filteredEntries.length === 0
                width: parent.width
                spacing: Theme.spacing.sm

                ShellIcon {
                    anchors.horizontalCenter: parent.horizontalCenter
                    icon.name: ClipboardHistory.error !== "" ? Icons.info : Icons.copy
                    icon.size: 32
                    icon.color: ClipboardHistory.error !== "" ? Theme.colors.alert : Theme.colors.fgMuted
                }
                UIText {
                    anchors.horizontalCenter: parent.horizontalCenter
                    width: parent.width
                    horizontalAlignment: Text.AlignHCenter
                    text: {
                        if (ClipboardHistory.loading)
                            return "Loading clipboard history...";
                        if (ClipboardHistory.error !== "")
                            return ClipboardHistory.error;
                        if (ClipboardHistory.entries.length === 0)
                            return "Clipboard history is empty";
                        return "No clipboard matches";
                    }
                    color: ClipboardHistory.error !== "" ? Theme.colors.alert : Theme.colors.fgMuted
                    font.pixelSize: Theme.font.body.medium
                    wrapMode: Text.Wrap
                }
                ShellButton {
                    anchors.horizontalCenter: parent.horizontalCenter
                    visible: ClipboardHistory.error !== "" && ClipboardHistory.entries.length === 0
                    text: "Retry"
                    icon.name: Icons.reset
                    enabled: !ClipboardHistory.loading
                    onClicked: ClipboardHistory.refresh()
                }
            }
        }

        UIText {
            visible: ClipboardHistory.busy || (ClipboardHistory.loading && ClipboardHistory.entries.length > 0)
            Layout.fillWidth: true
            horizontalAlignment: Text.AlignHCenter
            text: ClipboardHistory.busy ? "Updating clipboard..." : "Refreshing..."
            color: Theme.colors.fgMuted
            font.pixelSize: Theme.font.label.small
        }
    }
}
