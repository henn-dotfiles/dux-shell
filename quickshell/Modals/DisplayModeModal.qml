pragma ComponentBehavior: Bound

import QtQuick
import Quickshell.WindowManager
import qs.Common
import qs.Modals.Common
import qs.Modules.Settings.DisplayConfig
import qs.Services
import qs.DCommon.Widgets

// Win+P: extend, mirror, laptop only or external only.
DModal {
    id: root

    readonly property bool hasExternal: DisplayModeService.mode !== "none"
    property int selectedIndex: 0
    property string selectedResolution: ""
    property int revertCountdown: 0
    property real contentHeight: 530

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
    readonly property var outputChoices: [
        {
            "key": "extend",
            "label": I18n.tr("Extend")
        },
        {
            "key": "mirror",
            "label": I18n.tr("Mirror")
        },
        {
            "key": "off",
            "label": I18n.tr("Off")
        }
    ]
    // With several displays: which one the resolution applies to
    readonly property string targetSuffix: severalExternals ? " (" + (output?.model || DisplayModeService.external) + ")" : ""
    readonly property bool severalExternals: DisplayModeService.outputs.filter(o => !o.internal).length > 1
    readonly property bool showOutputs: severalExternals && DisplayModeService.pendingMode === ""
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
    modalHeight: Math.min(contentHeight, screenHeight - Theme.spacingXL * 2)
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
        DFlickable {
            anchors.fill: parent
            clip: true
            contentHeight: root.contentHeight
            interactive: contentHeight > height

            Column {
                x: Theme.spacingL
                y: Theme.spacingL
                width: parent.width - Theme.spacingL * 2
                spacing: Theme.spacingL

                onImplicitHeightChanged: root.contentHeight = implicitHeight + Theme.spacingL * 2
                Component.onCompleted: root.contentHeight = implicitHeight + Theme.spacingL * 2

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
                            height: 100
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

                Column {
                    width: parent.width
                    spacing: Theme.spacingS
                    visible: root.showOutputs

                    StyledText {
                        text: I18n.tr("Each display")
                        font.pixelSize: Theme.fontSizeSmall
                        color: Theme.surfaceTextMedium
                    }

                    Repeater {
                        model: DisplayModeService.outputs

                        Row {
                            id: outputRow
                            required property var modelData

                            width: parent.width
                            spacing: Theme.spacingS

                            StyledText {
                                width: parent.width - (100 + Theme.spacingS) * root.outputChoices.length
                                height: 36
                                text: outputRow.modelData.internal ? I18n.tr("Laptop screen") : outputRow.modelData.model || outputRow.modelData.name
                                font.pixelSize: Theme.fontSizeMedium
                                color: Theme.surfaceText
                                verticalAlignment: Text.AlignVCenter
                                elide: Text.ElideRight
                            }

                            Repeater {
                                model: root.outputChoices

                                Rectangle {
                                    id: outputChoice
                                    required property var modelData

                                    readonly property bool isActive: outputRow.modelData.mode === modelData.key

                                    width: 100
                                    height: 36
                                    // Keeps its place, so the buttons line up
                                    opacity: enabled ? 1 : 0
                                    enabled: !outputRow.modelData.internal || modelData.key !== "mirror"
                                    radius: Theme.cornerRadius
                                    color: isActive ? Theme.selectedContainer : outputMouse.containsMouse ? Theme.primaryHoverLight : Theme.floatingWindowNestedSurface

                                    StyledText {
                                        anchors.centerIn: parent
                                        text: outputRow.modelData.internal && outputChoice.modelData.key === "extend" ? I18n.tr("On") : outputChoice.modelData.label
                                        font.pixelSize: Theme.fontSizeSmall
                                        color: outputChoice.isActive ? Theme.onSelectedContainer : Theme.surfaceText
                                    }

                                    MouseArea {
                                        id: outputMouse
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            // The dialog may be on the screen that turns off
                                            if (outputChoice.modelData.key === "off")
                                                root.close();
                                            DisplayModeService.setOutput(outputRow.modelData.name, outputChoice.modelData.key);
                                        }
                                    }
                                }
                            }
                        }
                    }
                }

                Row {
                    width: parent.width
                    height: 130
                    spacing: Theme.spacingM
                    visible: DisplayModeService.mode !== "none" && DisplayModeService.mode !== "internal" && DisplayModeService.pendingMode === ""

                    Repeater {
                        model: [
                            {
                                "title": I18n.tr("Resolution") + root.targetSuffix,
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
                                height: 130 - Theme.fontSizeSmall - Theme.spacingL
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
                    visible: DisplayModeService.pendingMode === "" && DisplayModeService.mode !== "none" && monitorCanvas.filteredOutputs.length > 1

                    StyledText {
                        text: I18n.tr("Monitor Placement")
                        font.pixelSize: Theme.fontSizeSmall
                        color: Theme.surfaceTextMedium
                    }

                    MonitorCanvas {
                        id: monitorCanvas
                        width: parent.width
                        height: 190
                        applyOnDrop: true
                    }
                }

                Column {
                    width: parent.width
                    spacing: Theme.spacingS
                    visible: (DisplayModeService.mode === "extend" || DisplayModeService.mode === "custom") && DisplayModeService.pendingMode === "" && DisplayModeService.canBindWorkspaces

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
