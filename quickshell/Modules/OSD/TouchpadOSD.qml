import QtQuick
import qs.Common
import qs.Services

IconOSD {
    id: root

    osdKind: "touchpad"
    readonly property var touchpadSource: CompositorService.isLabwc ? LabwcService : NiriService

    iconName: touchpadSource.touchpadEnabled ? "touchpad_mouse" : "touchpad_mouse_off"
    iconColor: touchpadSource.touchpadEnabled ? Theme.primary : Theme.outline

    Connections {
        target: root.touchpadSource

        function onTouchpadToggled() {
            root.show();
        }
    }
}
