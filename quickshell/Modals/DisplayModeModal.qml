pragma ComponentBehavior: Bound

import QtQuick
import Quickshell.WindowManager
import qs.Common
import qs.Modals.Common
import qs.Services
import qs.DCommon.Widgets

// Win+P: extend, mirror, laptop only or external only.
DModal {
    id: root

    readonly property bool hasExternal: DisplayModeService.mode !== "none"
    property int selectedIndex: 0
    property string selectedResolution: ""
    property int revertCountdown: 0

    readonly property var placements: [
        {
            "key": "left",
            "label": I18n.tr("Left"),
            "icon": "arrow_back"
        },
        {
            "key": "above",
            "label": I18n.tr("Above"),
            "icon": "arrow_upward"
        },
        {
            "key": "right",
            "label": I18n.tr("Right"),
            "icon": "arrow_forward"
        }
    ]

    readonly property var output: WlrOutputService.outputs.find(o => o.name === DisplayModeService.external) ?? null
    readonly property string currentMode: output?.currentMode ? modeId(output.currentMode) : ""
    readonly property var displayModes: {
        const byId = {};
        for (const m of output?.modes ?? [])
            byId[modeId(m)] = m;
        return Object.keys(byId).map(id => ({
                    "id": id,
                    "width": byId[id].width,
                    "height": byId[id].height,
                    "refresh": byId[id].refresh,
                    "current": id === currentMode
                }));
    }
    readonly property var resolutions: {
        const areas = {};
        for (const m of displayModes)
            areas[m.width + "x" + m.height] = m.width * m.height;
        return Object.keys(areas).sort((a, b) => areas[b] - areas[a]).map(key => ({
                    "key": key
                }));
    }
    readonly property var refreshRates: displayModes.filter(m => m.width + "x" + m.height === selectedResolution).sort((a, b) => b.refresh - a.refresh)

    readonly property var workspaceList: WindowManager.windowsets.filter(w => w.shouldDisplay !== false).sort((a, b) => a.name.localeCompare(b.name, undefined, {
            "numeric": true
        }))
    readonly property int workspaceRows: Math.max(1, Math.ceil(workspaceList.length / 6))
    readonly property int workspaceSectionHeight: DisplayModeService.canBindWorkspaces ? Theme.spacingL + Theme.fontSizeSmall * 3 + Theme.spacingS * 2 + workspaceRows * 36 + (workspaceRows - 1) * Theme.spacingS + 8 : 0

    // The id the DMS server uses: refresh is in mHz
    function modeId(m) {
        return m.width + "x" + m.height + "@" + (m.refresh / 1000) + "Hz";
    }

    function shortName(name) {
        const match = /^Workspace (.+)$/.exec(name);
        return match ? match[1] : name;
    }

    function apply(index) {
        if (!hasExternal)
            return;
        close();
        DisplayModeService.setMode(DisplayModeService.modes[index].key);
    }

    function selectCurrent() {
        selectedIndex = Math.max(0, DisplayModeService.modes.findIndex(m => m.key === DisplayModeService.mode));
        const current = output?.currentMode;
        selectedResolution = current ? current.width + "x" + current.height : "";
    }

    function updateCountdown() {
        revertCountdown = Math.max(0, Math.ceil((DisplayModeService.revertAt - Date.now()) / 1000));
    }

    layerNamespace: "dms:display-mode"
    keepPopoutsOpen: true
    shouldBeVisible: false
    modalWidth: 540
    modalHeight: {
        const mode = DisplayModeService.mode;
        if (mode === "none" || mode === "internal")
            return 226;
        if (mode === "external")
            return 530 - (Theme.fontSizeSmall + Theme.spacingS + 40 + Theme.spacingL);
        return 530 + (mode === "extend" ? workspaceSectionHeight : 0);
    }
    enableShadow: true
    onBackgroundClicked: close()

    Component.onCompleted: {
        DisplayModeService.dialog = root;
        selectCurrent();
    }
    onCurrentModeChanged: selectCurrent()
    onShouldBeVisibleChanged: {
        if (shouldBeVisible)
            selectCurrent();
    }
    onShouldHaveFocusChanged: {
        if (shouldHaveFocus)
            Qt.callLater(() => modalFocusScope.forceActiveFocus());
    }

    Connections {
        target: DisplayModeService
        function onRevertAtChanged() {
            root.updateCountdown();
        }
    }

    Timer {
        interval: 1000
        repeat: true
        running: root.shouldBeVisible && DisplayModeService.pendingMode !== ""
        onTriggered: root.updateCountdown()
    }

    modalFocusScope.Keys.onPressed: event => {
        if (event.isAutoRepeat) {
            event.accepted = true;
            return;
        }

        switch (event.key) {
        case Qt.Key_Left:
        case Qt.Key_Right:
        case Qt.Key_Up:
        case Qt.Key_Down:
        case Qt.Key_Tab:
        case Qt.Key_Backtab:
            root.selectedIndex = (root.selectedIndex + 1) % DisplayModeService.modes.length;
            event.accepted = true;
            break;
        case Qt.Key_Space:
        case Qt.Key_Return:
        case Qt.Key_Enter:
            root.apply(root.selectedIndex);
            event.accepted = true;
            break;
        case Qt.Key_1:
            root.apply(0);
            event.accepted = true;
            break;
        case Qt.Key_2:
            root.apply(1);
            event.accepted = true;
            break;
        case Qt.Key_3:
            root.apply(2);
            event.accepted = true;
            break;
        case Qt.Key_4:
            root.apply(3);
            event.accepted = true;
            break;
        case Qt.Key_Escape:
            root.close();
            event.accepted = true;
            break;
        }
    }

    content: Component {
        Item {
            anchors.fill: parent

            Column {
                anchors.fill: parent
                anchors.margins: Theme.spacingL
                spacing: Theme.spacingL

                Column {
                    width: parent.width
                    spacing: Theme.spacingXS

                    StyledText {
                        text: I18n.tr("Display Mode")
                        font.pixelSize: Theme.fontSizeLarge
                        font.weight: Theme.fontWeightMedium
                        color: Theme.surfaceText
                    }

                    StyledText {
                        text: DisplayModeService.mode === "none" ? I18n.tr("No external display connected") : DisplayModeService.modes[root.selectedIndex].description
                        font.pixelSize: Theme.fontSizeSmall
                        color: Theme.surfaceTextMedium
                        width: parent.width
                        elide: Text.ElideRight
                    }
                }

                Row {
                    width: parent.width
                    spacing: Theme.spacingM

                    Repeater {
                        model: DisplayModeService.modes

                        Rectangle {
                            id: modeButton
                            required property int index
                            required property var modelData

                            readonly property bool isSelected: root.hasExternal && root.selectedIndex === index
                            readonly property bool isActive: DisplayModeService.mode === modelData.key

                            width: (parent.width - Theme.spacingM * (DisplayModeService.modes.length - 1)) / DisplayModeService.modes.length
                            height: 120
                            radius: Theme.cornerRadius
                            opacity: root.hasExternal ? 1 : 0.4
                            color: {
                                if (isActive)
                                    return Theme.selectedContainer;
                                if (isSelected)
                                    return Theme.primaryHoverLight;
                                return Theme.floatingWindowNestedSurface;
                            }
                            border.color: isSelected ? Theme.focusRingColor : Theme.outlineMedium
                            border.width: isSelected ? Theme.outlineWidthFocused : Theme.layerOutlineWidth

                            Column {
                                anchors.centerIn: parent
                                spacing: Theme.spacingS

                                DIcon {
                                    name: modeButton.modelData.icon
                                    size: Theme.iconSize + 16
                                    color: modeButton.isActive ? Theme.accentOnSelectedContainer : Theme.surfaceText
                                    filled: modeButton.isActive
                                    anchors.horizontalCenter: parent.horizontalCenter
                                }

                                StyledText {
                                    text: modeButton.modelData.label
                                    font.pixelSize: Theme.fontSizeMedium
                                    font.weight: Theme.fontWeightMedium
                                    color: modeButton.isActive ? Theme.onSelectedContainer : Theme.surfaceText
                                    anchors.horizontalCenter: parent.horizontalCenter
                                }
                            }

                            MouseArea {
                                anchors.fill: parent
                                enabled: root.hasExternal
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onEntered: root.selectedIndex = modeButton.index
                                onClicked: root.apply(modeButton.index)
                            }
                        }
                    }
                }

                Row {
                    width: parent.width
                    height: 170
                    spacing: Theme.spacingM
                    visible: DisplayModeService.mode !== "none" && DisplayModeService.mode !== "internal" && DisplayModeService.pendingMode === ""

                    Repeater {
                        model: [
                            {
                                "title": I18n.tr("Resolution"),
                                "rate": false
                            },
                            {
                                "title": I18n.tr("Refresh rate"),
                                "rate": true
                            }
                        ]

                        Column {
                            id: modeColumn
                            required property var modelData

                            width: (parent.width - Theme.spacingM) / 2
                            spacing: Theme.spacingS

                            StyledText {
                                text: modeColumn.modelData.title
                                font.pixelSize: Theme.fontSizeSmall
                                color: Theme.surfaceTextMedium
                            }

                            ListView {
                                width: parent.width
                                height: 170 - Theme.fontSizeSmall - Theme.spacingL
                                clip: true
                                spacing: 2
                                model: modeColumn.modelData.rate ? root.refreshRates : root.resolutions

                                delegate: Rectangle {
                                    id: modeRow
                                    required property var modelData

                                    readonly property bool isRate: modeColumn.modelData.rate
                                    readonly property bool isActive: isRate ? modelData.current : modelData.key === root.selectedResolution

                                    width: ListView.view.width
                                    height: 32
                                    radius: Theme.cornerRadius
                                    color: isActive ? Theme.selectedContainer : rowMouse.containsMouse ? Theme.primaryHoverLight : Theme.floatingWindowNestedSurface

                                    StyledText {
                                        anchors.centerIn: parent
                                        text: modeRow.isRate ? (modeRow.modelData.refresh / 1000).toFixed(2) + " Hz" : modeRow.modelData.key
                                        font.pixelSize: Theme.fontSizeSmall
                                        color: modeRow.isActive ? Theme.onSelectedContainer : Theme.surfaceText
                                    }

                                    MouseArea {
                                        id: rowMouse
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            if (!modeRow.isRate)
                                                root.selectedResolution = modeRow.modelData.key;
                                            else if (!modeRow.modelData.current)
                                                DisplayModeService.setResolution(modeRow.modelData.id);
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                Column {
                    width: parent.width
                    spacing: Theme.spacingS
                    visible: DisplayModeService.mode !== "none" && DisplayModeService.mode !== "internal" && DisplayModeService.mode !== "external" && DisplayModeService.pendingMode === ""

                    StyledText {
                        text: I18n.tr("Monitor Placement")
                        font.pixelSize: Theme.fontSizeSmall
                        color: Theme.surfaceTextMedium
                    }

                    Row {
                        width: parent.width
                        spacing: Theme.spacingM

                        Repeater {
                            model: root.placements

                            Rectangle {
                                id: placementButton
                                required property var modelData

                                readonly property bool isActive: DisplayModeService.placement === modelData.key

                                width: (parent.width - Theme.spacingM * 2) / 3
                                height: 40
                                radius: Theme.cornerRadius
                                color: isActive ? Theme.selectedContainer : placementMouse.containsMouse ? Theme.primaryHoverLight : Theme.floatingWindowNestedSurface

                                Row {
                                    anchors.centerIn: parent
                                    spacing: Theme.spacingXS

                                    DIcon {
                                        name: placementButton.modelData.icon
                                        size: Theme.iconSize - 4
                                        color: placementButton.isActive ? Theme.accentOnSelectedContainer : Theme.surfaceText
                                        anchors.verticalCenter: parent.verticalCenter
                                    }

                                    StyledText {
                                        text: placementButton.modelData.label
                                        font.pixelSize: Theme.fontSizeSmall
                                        color: placementButton.isActive ? Theme.onSelectedContainer : Theme.surfaceText
                                        anchors.verticalCenter: parent.verticalCenter
                                    }
                                }

                                MouseArea {
                                    id: placementMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: DisplayModeService.setPlacement(placementButton.modelData.key)
                                }
                            }
                        }
                    }
                }

                Column {
                    width: parent.width
                    spacing: Theme.spacingS
                    visible: DisplayModeService.mode === "extend" && DisplayModeService.pendingMode === "" && DisplayModeService.canBindWorkspaces

                    StyledText {
                        text: I18n.tr("Workspaces on External Display")
                        font.pixelSize: Theme.fontSizeSmall
                        color: Theme.surfaceTextMedium
                    }

                    Flow {
                        width: parent.width
                        spacing: Theme.spacingS

                        Repeater {
                            model: root.workspaceList

                            Rectangle {
                                id: workspaceChip
                                required property var modelData

                                readonly property bool isActive: DisplayModeService.isOnExternal(modelData)

                                width: (parent.width - Theme.spacingS * 5) / 6
                                height: 36
                                radius: Theme.cornerRadius
                                color: isActive ? Theme.selectedContainer : workspaceMouse.containsMouse ? Theme.primaryHoverLight : Theme.floatingWindowNestedSurface

                                StyledText {
                                    anchors.centerIn: parent
                                    width: parent.width - Theme.spacingS
                                    horizontalAlignment: Text.AlignHCenter
                                    elide: Text.ElideRight
                                    text: root.shortName(workspaceChip.modelData.name)
                                    font.pixelSize: Theme.fontSizeSmall
                                    color: workspaceChip.isActive ? Theme.onSelectedContainer : Theme.surfaceText
                                }

                                MouseArea {
                                    id: workspaceMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: DisplayModeService.toggleWorkspace(workspaceChip.modelData)
                                }
                            }
                        }
                    }

                    StyledText {
                        text: I18n.tr("Highlighted workspaces are on the external display.")
                        font.pixelSize: Theme.fontSizeSmall
                        color: Theme.surfaceTextMedium
                        width: parent.width
                        wrapMode: Text.WordWrap
                    }
                }

                Column {
                    width: parent.width
                    spacing: Theme.spacingM
                    visible: DisplayModeService.pendingMode !== ""

                    StyledText {
                        text: I18n.tr("Keep %1? Reverting in %2s").arg(DisplayModeService.pendingMode).arg(root.revertCountdown)
                        font.pixelSize: Theme.fontSizeMedium
                        color: Theme.surfaceText
                    }

                    Row {
                        width: parent.width
                        spacing: Theme.spacingM

                        Repeater {
                            model: [
                                {
                                    "label": I18n.tr("Keep"),
                                    "keep": true
                                },
                                {
                                    "label": I18n.tr("Revert"),
                                    "keep": false
                                }
                            ]

                            Rectangle {
                                id: confirmButton
                                required property var modelData

                                width: (parent.width - Theme.spacingM) / 2
                                height: 40
                                radius: Theme.cornerRadius
                                color: modelData.keep ? Theme.selectedContainer : Theme.floatingWindowNestedSurface

                                StyledText {
                                    anchors.centerIn: parent
                                    text: confirmButton.modelData.label
                                    font.pixelSize: Theme.fontSizeMedium
                                    color: confirmButton.modelData.keep ? Theme.onSelectedContainer : Theme.surfaceText
                                }

                                MouseArea {
                                    anchors.fill: parent
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: confirmButton.modelData.keep ? DisplayModeService.confirm() : DisplayModeService.revert()
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
