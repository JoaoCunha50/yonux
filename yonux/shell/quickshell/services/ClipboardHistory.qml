pragma Singleton
import QtQuick
import Quickshell
import Quickshell.Io
import qs.services

Singleton {
    id: root

    property var _entries: []
    property bool _loading: false
    property bool _busy: false
    property string _error: ""
    property int _generation: 0
    property bool _refreshPending: false
    property var _thumbnailStates: ({})
    property var _thumbnailPaths: ({})
    property var _thumbnailQueue: []

    readonly property var entries: _entries
    readonly property bool loading: _loading
    readonly property bool busy: _busy
    readonly property string error: _error

    signal copySucceeded(string requester)
    signal operationFailed(string action, string message)

    function entryKey(entry: var): string {
        return `${entry.id}-${entry.revision}`;
    }

    function thumbnailState(entry: var): string {
        return _thumbnailStates[entryKey(entry)] ?? "missing";
    }

    function thumbnailPath(entry: var): string {
        return _thumbnailPaths[entryKey(entry)] ?? "";
    }

    function refresh(): void {
        if (_busy || refreshProcess.running) {
            _refreshPending = true;
            return;
        }
        _generation += 1;
        _thumbnailQueue = [];
        _loading = true;
        refreshProcess.generation = _generation;
        refreshProcess.running = true;
    }

    function copy(id: string, mime: string, requester: string): void {
        startOperation("copy", ["copy", id, mime], { requester });
    }

    function remove(id: string): void {
        startOperation("delete", ["delete", id], { id });
    }

    function wipe(): void {
        startOperation("wipe", ["wipe"], {});
    }

    function startOperation(action: string, args: var, context: var): void {
        if (_busy || _loading)
            return;
        _busy = true;
        operationProcess.action = action;
        operationProcess.context = context;
        operationProcess.command = ["yonux-ipc", "clipboard"].concat(args);
        operationProcess.running = true;
    }

    function ensureThumbnail(entry: var): void {
        if (!entry?.image)
            return;
        const key = entryKey(entry);
        const state = _thumbnailStates[key] ?? "missing";
        if (state !== "missing")
            return;
        setThumbnail(key, "loading", "");
        _thumbnailQueue = _thumbnailQueue.concat([{ id: entry.id, revision: entry.revision, key, generation: _generation }]);
        startNextThumbnail();
    }

    function setThumbnail(key: string, state: string, path: string): void {
        const states = Object.assign({}, _thumbnailStates);
        const paths = Object.assign({}, _thumbnailPaths);
        states[key] = state;
        if (path === "")
            delete paths[key];
        else
            paths[key] = path;
        _thumbnailStates = states;
        _thumbnailPaths = paths;
    }

    function startNextThumbnail(): void {
        if (thumbnailProcess.running || _thumbnailQueue.length === 0)
            return;
        const queue = _thumbnailQueue.slice();
        const job = queue.shift();
        _thumbnailQueue = queue;
        if (job.generation !== _generation || !_entries.some(entry => entryKey(entry) === job.key)) {
            startNextThumbnail();
            return;
        }
        thumbnailProcess.job = job;
        thumbnailProcess.command = ["yonux-ipc", "clipboard", "thumbnail", job.id, job.revision];
        thumbnailProcess.running = true;
    }

    function reportFailure(action: string, detail: string): void {
        const message = detail.trim() || `Clipboard ${action} failed`;
        _error = message;
        operationFailed(action, message);
        Alerts.error("Clipboard error", message);
    }

    function finishPendingRefresh(): void {
        if (_refreshPending && !_busy && !refreshProcess.running) {
            _refreshPending = false;
            Qt.callLater(refresh);
        }
    }

    Process {
        id: refreshProcess
        property int generation: 0
        command: ["yonux-ipc", "clipboard", "list"]
        stdout: StdioCollector { id: refreshOutput }
        stderr: StdioCollector { id: refreshError }

        onExited: code => {
            root._loading = false;
            if (code !== 0) {
                root.reportFailure("load", refreshError.text);
                root.finishPendingRefresh();
                return;
            }
            try {
                const raw = JSON.parse(refreshOutput.text);
                if (!Array.isArray(raw))
                    throw new Error("clipboard list is not an array");
                const parsed = raw.map((entry, index) => {
                    const id = String(entry.id ?? "");
                    const revision = String(entry.revision ?? "");
                    const timestamp = Number(entry.timestamp ?? 0);
                    if (!/^\d+$/.test(id) || !/^\d+$/.test(revision) || !Number.isSafeInteger(timestamp) || timestamp < 0)
                        throw new Error(`invalid clipboard entry at index ${index}`);
                    const mime = String(entry.mime ?? "");
                    const format = String(entry.format ?? "");
                    return {
                        id,
                        revision,
                        timestamp,
                        mime,
                        format,
                        preview: String(entry.preview ?? ""),
                        image: format !== "" || mime.startsWith("image/"),
                        sourceIndex: index
                    };
                });
                if (refreshProcess.generation === root._generation) {
                    const active = new Set(parsed.map(entry => root.entryKey(entry)));
                    const states = {};
                    const paths = {};
                    for (const key of active) {
                        if (root._thumbnailStates[key] === "ready" && root._thumbnailPaths[key]) {
                            states[key] = "ready";
                            paths[key] = root._thumbnailPaths[key];
                        }
                    }
                    root._entries = parsed;
                    root._thumbnailStates = states;
                    root._thumbnailPaths = paths;
                    root._error = "";
                }
            } catch (error) {
                root.reportFailure("load", String(error));
            }
            root.finishPendingRefresh();
        }
    }

    Process {
        id: operationProcess
        property string action: ""
        property var context: ({})
        command: []
        stderr: StdioCollector { id: operationError }

        onExited: code => {
            const finishedAction = action;
            const finishedContext = context;
            root._busy = false;
            if (code !== 0) {
                root.reportFailure(finishedAction, operationError.text);
                root.finishPendingRefresh();
                return;
            }
            root._error = "";
            if (finishedAction === "copy") {
                root.copySucceeded(finishedContext.requester ?? "");
            } else {
                if (finishedAction === "wipe") {
                    root._thumbnailStates = {};
                    root._thumbnailPaths = {};
                } else if (finishedAction === "delete") {
                    const prefix = `${finishedContext.id}-`;
                    const states = {};
                    const paths = {};
                    for (const key of Object.keys(root._thumbnailStates)) {
                        if (!key.startsWith(prefix)) {
                            states[key] = root._thumbnailStates[key];
                            if (root._thumbnailPaths[key])
                                paths[key] = root._thumbnailPaths[key];
                        }
                    }
                    root._thumbnailStates = states;
                    root._thumbnailPaths = paths;
                }
                root._refreshPending = true;
            }
            root.finishPendingRefresh();
        }
    }

    Process {
        id: thumbnailProcess
        property var job: ({})
        command: []
        stdout: StdioCollector { id: thumbnailOutput }
        stderr: StdioCollector { id: thumbnailError }

        onExited: code => {
            const finished = job;
            if (finished.generation === root._generation && root._entries.some(entry => root.entryKey(entry) === finished.key)) {
                const path = thumbnailOutput.text.trim();
                if (code === 0 && path !== "")
                    root.setThumbnail(finished.key, "ready", path);
                else {
                    console.warn("clipboard thumbnail:", thumbnailError.text.trim() || `failed for ${finished.id}`);
                    root.setThumbnail(finished.key, "failed", "");
                }
            }
            root.startNextThumbnail();
        }
    }
}
