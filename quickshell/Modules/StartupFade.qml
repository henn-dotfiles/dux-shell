pragma ComponentBehavior: Bound

import QtQuick
import Quickshell
import Quickshell.Io
import Quickshell.Wayland
import qs.DCommon.Session

// Fades the desktop in from black at the first shell start of a login session.
// The greeter hands over a black screen and the whole desktop used to appear in
// one frame. The marker lives in XDG_RUNTIME_DIR, which goes away with the
// user's last session, so `dms restart` and hot reloads do not fade again.
Scope {
    id: root

    required property bool shellReady

    readonly property int revealDuration: LockMetrics.effectsDuration > 0 ? 380 : 0
    property bool active: false
    property real curtainOpacity: 1

    Component.onCompleted: {
        if (revealDuration > 0)
            freshCheck.running = true;
    }

    onShellReadyChanged: {
        if (shellReady)
            reveal();
    }

    function reveal() {
        if (!active)
            return;
        fallbackTimer.stop();
        curtainOpacity = 0;
        doneTimer.restart();
    }

    Process {
        id: freshCheck
        // Report "fresh" only to the start that creates the marker, so one
        // login session fades once.
        command: ["sh", "-c", 'f="${XDG_RUNTIME_DIR:-/tmp}/dms-startup-faded"; [ -e "$f" ] || { : > "$f" && echo fresh; }']

        stdout: StdioCollector {
            onStreamFinished: {
                if (text.trim() !== "fresh")
                    return;
                // Nothing left to hide if the shell is already up.
                if (root.shellReady)
                    return;
                root.active = true;
                fallbackTimer.restart();
            }
        }
    }

    // Never leave the session stuck behind black when shellReady never arrives.
    Timer {
        id: fallbackTimer
        interval: 8000
        repeat: false
        onTriggered: root.reveal()
    }

    Timer {
        id: doneTimer
        interval: root.revealDuration
        repeat: false
        onTriggered: root.active = false
    }

    Variants {
        model: root.active ? Quickshell.screens : []

        PanelWindow {
            required property var modelData

            screen: modelData
            color: "transparent"
            // Input must reach the desktop while the curtain fades.
            mask: Region {}

            WlrLayershell.layer: WlrLayershell.Overlay
            WlrLayershell.namespace: "dms:startup-curtain"
            WlrLayershell.exclusiveZone: -1
            WlrLayershell.keyboardFocus: WlrKeyboardFocus.None

            anchors {
                left: true
                right: true
                top: true
                bottom: true
            }

            Rectangle {
                anchors.fill: parent
                color: "black"
                opacity: root.curtainOpacity

                Behavior on opacity {
                    NumberAnimation {
                        duration: root.revealDuration
                        easing.type: Easing.OutCubic
                    }
                }
            }
        }
    }
}
