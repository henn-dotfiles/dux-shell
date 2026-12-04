pragma ComponentBehavior: Bound

import QtQuick
import Quickshell.Wayland
import qs.Common
import qs.Modules.ScreenCorners
import qs.DCommon.Session

FocusScope {
    id: root

    required property WlSessionLock lock
    required property var pam
    required property string sharedPasswordBuffer
    required property string screenName
    property bool inputRevealed: false
    signal inputRevealRequested(bool revealed)

    required property bool isLocked
    property bool fadingOut: false
    property bool contentShown: false
    // Slower than LockMetrics.effectsDuration on purpose, so the lock screen
    // visibly fades in and out instead of blinking.
    readonly property int fadeDuration: LockMetrics.effectsDuration > 0 ? 220 : 0

    signal passwordChanged(string newPassword)
    signal unlockRequested

    HoverHandler {
        enabled: root.pam.awaitingActivityRetry
        onPointChanged: root.pam.retryFprintOnActivity()
    }

    PointHandler {
        onActiveChanged: {
            if (active)
                root.pam.retryFprintOnActivity();
        }
    }

    Keys.onPressed: event => {
        root.pam.retryFprintOnActivity();
        if (videoScreensaver.active && videoScreensaver.inputEnabled) {
            videoScreensaver.dismiss();
            event.accepted = true;
        }
    }

    Rectangle {
        anchors.fill: parent
        color: "transparent"
    }

    LockScreenContent {
        id: lockContent

        anchors.fill: parent
        demoMode: false
        sessionLock: root.lock
        pam: root.pam
        passwordBuffer: root.sharedPasswordBuffer
        inputRevealed: root.inputRevealed
        onInputRevealRequested: revealed => root.inputRevealRequested(revealed)
        screenName: root.screenName
        enabled: !videoScreensaver.active
        focus: !videoScreensaver.active
        opacity: (videoScreensaver.active || !root.contentShown || root.fadingOut) ? 0 : 1
        onUnlockRequested: root.unlockRequested()
        onPasswordEdited: text => root.passwordChanged(text)

        Behavior on opacity {
            NumberAnimation {
                duration: root.fadeDuration
                easing.type: Easing.OutCubic
            }
        }
    }

    VideoScreensaver {
        id: videoScreensaver
        anchors.fill: parent
        screenName: root.screenName
        onDismissed: Qt.callLater(() => lockContent.focusPasswordField())
    }

    Loader {
        anchors.fill: parent
        active: SettingsData.screenCornersEnabled
        sourceComponent: ScreenCornerShape {}
    }

    Component.onCompleted: {
        forceActiveFocus();
        // Next tick, so the Behavior animates from 0 instead of starting at 1.
        Qt.callLater(() => root.contentShown = true);
    }

    onIsLockedChanged: {
        if (isLocked) {
            forceActiveFocus();
            lockContent.resetLockState();
            if (SettingsData.lockScreenVideoEnabled) {
                videoScreensaver.start();
            }
            return;
        }
        lockContent.unlocking = false;
    }
}
