pragma ComponentBehavior: Bound

import QtQuick
import Quickshell
import qs.Common
import qs.Services

// Shows xdg-desktop-portal FileChooser requests from the DMS server, one at a
// time, and sends the result back with filechooser.respond.
Scope {
    id: root

    property var queue: []
    property var current: null

    function respond(accepted, paths) {
        const request = current;
        current = null;
        if (request) {
            DMSService.sendRequest("filechooser.respond", {
                "id": request.id,
                "accepted": accepted,
                "paths": paths || []
            });
        }
        Qt.callLater(showNext);
    }

    function showNext() {
        if (current || queue.length === 0)
            return;
        current = queue.shift();
        modalLoader.active = true;
        const modal = modalLoader.item;
        if (!modal) {
            respond(false, []);
            return;
        }
        modal.browserTitle = current.title || I18n.tr("Select File", "default file browser window title");
        modal.folderMode = current.mode === "openFolder";
        modal.saveMode = current.mode === "save";
        modal.multiple = current.multiple === true;
        modal.fileExtensions = current.filters || [];
        modal.defaultFileName = current.currentName || "";
        modal.revealPath = current.currentFolder || "";
        modal.open();
    }

    Connections {
        target: DMSService

        function onFileChooserRequested(data) {
            if (!data?.id)
                return;
            if (data.closed) {
                // The app dropped the dialog: the server already answered the portal.
                root.queue = root.queue.filter(request => request.id !== data.id);
                if (root.current?.id === data.id) {
                    root.current = null;
                    modalLoader.item?.close();
                }
                return;
            }
            // The server replays open requests when the subscription re-dials.
            if (root.current?.id === data.id || root.queue.some(request => request.id === data.id))
                return;
            root.queue.push(data);
            root.showNext();
        }

        function onConnectionStateChanged() {
            // The server cancels pending requests when the shell disconnects.
            if (DMSService.isConnected)
                return;
            root.queue = [];
            root.current = null;
            modalLoader.item?.close();
        }
    }

    LazyLoader {
        id: modalLoader
        active: false

        FileBrowserSurfaceModal {
            browserType: "portal"
            onAccepted: paths => root.respond(true, paths)
            onRejected: root.respond(false, [])
        }
    }
}
