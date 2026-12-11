pragma Singleton
pragma ComponentBehavior: Bound

import QtQuick
import Quickshell
import Quickshell.WindowManager
import qs.Common
import qs.Services

// Extend, mirror, internal only and external only (henn labwc fork only). The
// DMS server switches modes, saves layouts per set of monitors and reverts
// unconfirmed changes, so a shell crash can't leave a black screen.
Singleton {
    id: root
    readonly property var log: Log.scoped("DisplayModeService")

    property bool supported: false
    // One of: none, extend, mirror, internal, external, custom (some mirror, others extend)
    property string mode: "none"
    // Name of the output that resolution and refresh rate apply to
    property string external: ""
    // Resolution waiting for confirmation, and when it reverts (Unix ms)
    property string pendingMode: ""
    property double revertAt: 0
    // The laptop screen and external displays: name, model, mode (extend, mirror or off) and internal
    property var outputs: []

    readonly property var modes: [
        {
            "key": "extend",
            "label": I18n.tr("Extend"),
            "icon": "desktop_windows",
            "description": I18n.tr("Use each screen separately")
        },
        {
            "key": "mirror",
            "label": I18n.tr("Mirror"),
            "icon": "content_copy",
            "description": I18n.tr("Show the laptop screen on the external display")
        },
        {
            "key": "internal",
            "label": I18n.tr("Laptop only"),
            "icon": "laptop",
            "description": I18n.tr("Use only the laptop screen and turn the external display off")
        },
        {
            "key": "external",
            "label": I18n.tr("External only"),
            "icon": "monitor",
            "description": I18n.tr("Use only the external display and turn the laptop screen off")
        }
    ]

    property var dialog: null
    property bool dialogWanted: false

    function _update(state) {
        if (root.mode === "external" && state.mode === "none")
            ToastService.showWarning(I18n.tr("External display disconnected, laptop screen turned on"));
        supported = state.supported;
        mode = state.mode;
        external = state.external;
        pendingMode = state.pendingMode;
        revertAt = state.revertAt;
        outputs = state.outputs ?? [];
    }

    function _send(method, value, callback, params) {
        DMSService.sendRequest("displaymode." + method, Object.assign({
            "value": value ?? ""
        }, params), response => {
            if (response?.error) {
                log.warn(method, "failed:", response.error);
                ToastService.showWarning(response.error.charAt(0).toUpperCase() + response.error.slice(1));
            }
            if (callback)
                callback(!response?.error);
        });
    }

    function setMode(key) {
        _send("set", key);
    }

    function setOutput(name, key) {
        _send("setOutput", key, null, {
            "output": name
        });
    }

    function toggleMirror() {
        _send("toggle");
    }

    function setResolution(id) {
        _send("setMode", id);
    }

    // In layout coordinates
    function setPosition(name, x, y, callback) {
        _send("setPosition", "", callback, {
            "output": name,
            "x": x,
            "y": y
        });
    }

    function arm(callback) {
        _send("arm", "", callback);
    }

    function confirm() {
        _send("confirm");
    }

    function revert(callback) {
        _send("revert", "", callback);
    }

    // Returns whether the dialog is open afterwards.
    function toggleDialog() {
        if (dialog?.shouldBeVisible) {
            dialog.close();
            return false;
        }
        dialogWanted = true;
        Qt.callLater(() => dialog?.open());
        return true;
    }

    Connections {
        target: DMSService
        function onDisplayModeStateUpdate(data) {
            root._update(data);
        }
        function onIsConnectedChanged() {
            if (!DMSService.isConnected)
                root.supported = false;
        }
    }

    // Subscribing sends the state once, maybe before this singleton exists.
    Component.onCompleted: {
        if (!DMSService.isConnected)
            return;
        DMSService.sendRequest("displaymode.getState", null, response => {
            if (response?.result)
                root._update(response.result);
        });
    }

    // Workspaces on the external display (labwc with <desktops perOutput="yes">).
    readonly property var externalWorkspaces: SessionData.externalDisplayWorkspaces
    readonly property var internalScreen: Quickshell.screens.find(s => _isInternal(s.name)) || null
    readonly property var externalScreen: Quickshell.screens.find(s => s.name === external) || Quickshell.screens.find(s => !_isInternal(s.name)) || null
    readonly property var _internalProjection: internalScreen ? WindowManager.screenProjection(internalScreen) : null
    readonly property var _externalProjection: externalScreen ? WindowManager.screenProjection(externalScreen) : null
    readonly property bool canBindWorkspaces: supported && !!_internalProjection && !!_externalProjection && WindowManager.windowsets.some(w => w.canSetProjection)

    onExternalWorkspacesChanged: workspaceTimer.restart()
    on_ExternalProjectionChanged: workspaceTimer.restart()
    onCanBindWorkspacesChanged: workspaceTimer.restart()

    // External displays that already had their workspaces
    property var _settledScreens: []

    Connections {
        target: Quickshell
        function onScreensChanged() {
            workspaceTimer.restart();
        }
    }

    function _isInternal(name) {
        return /^(eDP|LVDS|DSI)/.test(name);
    }

    function isOnExternal(windowset) {
        const projection = windowset.projection;
        return !!projection && !!externalScreen && projection.screens.some(s => s.name === externalScreen.name);
    }

    // Moves a workspace to the other display and remembers the choice.
    // labwc refuses to move the last workspace off a display.
    function toggleWorkspace(windowset) {
        const toExternal = !isOnExternal(windowset);
        windowset.setProjection(toExternal ? _externalProjection : _internalProjection);
        const list = externalWorkspaces.filter(n => n !== windowset.name);
        if (toExternal)
            list.push(windowset.name);
        SessionData.externalDisplayWorkspaces = list;
        SessionData.saveSettings();
    }

    // Puts the saved workspaces on the external display after it is plugged in. Not on
    // one that only became the external display because another was turned off or
    // mirrors: it keeps its own.
    // Workspaces labwc placed there on its own go back to the laptop screen.
    function _applyWorkspaces() {
        const present = Quickshell.screens.map(s => s.name).filter(n => !_isInternal(n));
        if (!canBindWorkspaces) {
            _settledScreens = _settledScreens.filter(n => present.includes(n));
            return;
        }
        if (externalWorkspaces.length === 0)
            return;
        const isNew = !_settledScreens.includes(externalScreen.name);
        _settledScreens = present;
        // After a restart every display looks new, also one that only stands in.
        if (!isNew || outputs.some(o => !o.internal && o.mode !== "extend"))
            return;
        const all = WindowManager.windowsets.filter(w => w.canSetProjection);
        const extra = all.filter(w => !externalWorkspaces.includes(w.name) && isOnExternal(w));
        // Move the wanted ones first, so the external display is never left empty.
        for (const w of all) {
            if (externalWorkspaces.includes(w.name) && !isOnExternal(w))
                w.setProjection(_externalProjection);
        }
        for (const w of extra)
            w.setProjection(_internalProjection);
    }

    Timer {
        id: workspaceTimer
        interval: 800
        onTriggered: root._applyWorkspaces()
    }
}
