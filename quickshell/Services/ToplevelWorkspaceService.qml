pragma Singleton
pragma ComponentBehavior: Bound

import QtQuick
import Quickshell
import Quickshell.Wayland
import qs.Common
import qs.Services

// Moves windows to workspaces by dragging (henn labwc fork only): app icons
// dropped on a workspace button, and windows dragged by their titlebar and
// dropped on one. The DMS server talks zhenn_toplevel_workspace_manager_v1.
// Version 2 also tiles windows to regions, for snap layout pickers, and
// version 3 reports window drags so a picker can follow them.
Singleton {
    id: root
    readonly property var log: Log.scoped("ToplevelWorkspaceService")

    property bool supported: false
    // Windows can be tiled to regions with snapToplevel()
    property bool snapSupported: false
    // toplevelMoved and toplevelMoveEnded are emitted
    property bool dragSupported: false

    // A titlebar drag ended over a panel: {id, x, y, appId, title}, with
    // x/y in global (layout) coordinates. A workspace button under x/y
    // answers with moveDropped().
    signal toplevelDropped(var data)
    // A window is dragged: {x, y, appId, title}, x/y in layout
    // coordinates, about 30 times a second
    signal toplevelMoved(var data)
    // The drag ended: {x, y}, after toplevelDropped
    signal toplevelMoveEnded(var data)

    function refresh() {
        if (!DMSService.isConnected) {
            supported = false;
            snapSupported = false;
            dragSupported = false;
            return;
        }
        DMSService.sendRequest("toplevelws.supported", null, response => {
            root.supported = !!response?.result?.supported;
            root.snapSupported = !!response?.result?.snap;
            root.dragSupported = !!response?.result?.drag;
        });
    }

    // Position among windows with the same app id and title, in creation
    // order, which is how the server tells such windows apart
    function _indexOf(toplevel) {
        const all = ToplevelManager.toplevels?.values ?? [];
        let index = 0;
        for (const t of all) {
            if (t === toplevel)
                return index;
            if (t.appId === toplevel.appId && t.title === toplevel.title)
                index++;
        }
        return -1;
    }

    function moveToplevel(toplevel, workspaceName) {
        if (!supported || !toplevel || !workspaceName)
            return;
        const index = _indexOf(toplevel);
        if (index < 0)
            return;
        DMSService.sendRequest("toplevelws.move", {
            "appId": toplevel.appId ?? "",
            "title": toplevel.title ?? "",
            "index": index,
            "workspace": workspaceName
        }, response => {
            if (response?.error)
                root.log.warn("move failed:", response.error);
        });
    }

    // Tile a window to a region of its output: an rc.xml region name, or
    // "@snap:x,y,width,height" in percent of the usable area.
    function snapToplevel(toplevel, region) {
        if (!snapSupported || !toplevel || !region)
            return;
        const index = _indexOf(toplevel);
        if (index < 0)
            return;
        DMSService.sendRequest("toplevelws.snap", {
            "appId": toplevel.appId ?? "",
            "title": toplevel.title ?? "",
            "index": index,
            "region": region
        }, response => {
            if (response?.error)
                root.log.warn("snap failed:", response.error);
        });
    }

    function moveDropped(dropId, workspaceName) {
        DMSService.sendRequest("toplevelws.moveDropped", {
            "id": dropId,
            "workspace": workspaceName
        }, response => {
            if (response?.error)
                root.log.warn("move of dropped window failed:", response.error);
        });
    }

    Component.onCompleted: refresh()

    Connections {
        target: DMSService
        function onIsConnectedChanged() {
            root.refresh();
        }
        function onToplevelWorkspaceDropped(data) {
            if (data?.type === "move")
                root.toplevelMoved(data);
            else if (data?.type === "moveEnd")
                root.toplevelMoveEnded(data);
            else
                root.toplevelDropped(data);
        }
    }
}
