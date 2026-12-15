pragma Singleton
pragma ComponentBehavior: Bound

import QtQuick
import Quickshell
import Quickshell.Io

Singleton {
    id: root

    // Exit the labwc session. Used by SessionService when the user
    // triggers logout and no custom logout command is configured.
    function quit() {
        Quickshell.execDetached(["labwc", "--exit"]);
    }

    // labwc has no action to switch the touchpad off, so flip the kernel's
    // inhibited switch of every touchpad. A udev rule must make it writable.
    property bool touchpadEnabled: true
    signal touchpadToggled

    function toggleTouchpad(): string {
        if (touchpadToggleProcess.running)
            return "busy";
        touchpadToggleProcess.running = true;
        return "ok";
    }

    Process {
        id: touchpadToggleProcess
        command: ["sh", "-c", "s=; for d in /sys/class/input/input*; do udevadm info -q property -p \"$d\" | grep -qx ID_INPUT_TOUCHPAD=1 || continue; v=$((1 - $(cat \"$d/inhibited\"))); echo $v > \"$d/inhibited\" && s=$v; done; echo $s"]
        stdout: StdioCollector {
            onStreamFinished: {
                const state = text.trim();
                if (state === "") {
                    console.warn("LabwcService: no writable touchpad found");
                    return;
                }
                root.touchpadEnabled = state === "0";
                root.touchpadToggled();
            }
        }
    }
}
