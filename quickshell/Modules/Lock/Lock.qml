pragma ComponentBehavior: Bound

import QtQuick
import Quickshell
import Quickshell.Io
import Quickshell.Wayland
import qs.Common
import qs.DCommon.Session
import qs.Services
import qs.DCommon.Session

Scope {
    id: root

    readonly property var log: Log.scoped("Lock")

    property string sharedPasswordBuffer: ""
    property bool inputRevealed: false
    property bool shouldLock: false
    property bool unlockFading: false
    property bool unlockCurtain: false
    property bool unlockCurtainInstant: false
    property real unlockCurtainOpacity: 1
    // Deliberately slower than LockMetrics.effectsDuration: the unlock reads as
    // fade out, hold on black, fade in.
    readonly property int unlockFadeDuration: LockMetrics.effectsDuration > 0 ? 220 : 0
    readonly property int unlockHoldDuration: LockMetrics.effectsDuration > 0 ? 280 : 0
    readonly property int unlockRevealDuration: LockMetrics.effectsDuration > 0 ? 380 : 0

    onSharedPasswordBufferChanged: {
        if (!powerOffFadeTimer.running)
            return;
        cancelPowerOffFade();
    }

    onShouldLockChanged: {
        inputRevealed = false;
        // Clear a stale fade before a new surface maps, never on unlock: the
        // surface is torn down in the same frame and would flash at opacity 1.
        if (shouldLock) {
            unlockFading = false;
            unlockFadeTimer.stop();
            unlockHoldTimer.stop();
            unlockRevealTimer.stop();
            unlockCurtain = false;
        }
        IdleService.isShellLocked = shouldLock;
    }

    property bool lockInitiatedLocally: false
    property bool pendingLock: false
    readonly property int maxLockRetries: 3
    property int lockRetryAttempts: 0
    property bool lockRetryPending: false
    property bool lockPowerOffArmed: false
    property bool customLockerSpawned: false
    readonly property bool powerOffOnLock: SettingsData.lockScreenPowerOffMonitorsOnLock || IdleService.lockPowerOffRequested
    property real powerOffFadeTarget: 0
    property bool powerOffFadeInstant: false

    function beginPowerOff() {
        if (!SettingsData.fadeToDpmsEnabled || SettingsData.fadeToDpmsGracePeriod <= 0) {
            applyMonitorsOff();
            return;
        }
        powerOffFadeInstant = false;
        powerOffFadeTarget = 1;
        powerOffFadeTimer.restart();
    }

    function applyMonitorsOff() {
        IdleService.monitorsOff = true;
        CompositorService.powerOffMonitors();
        dpmsReapplyTimer.start();
    }

    function resetPowerOffFade() {
        powerOffFadeTimer.stop();
        powerOffFadeInstant = true;
        powerOffFadeTarget = 0;
    }

    function cancelPowerOffFade() {
        resetPowerOffFade();
        IdleService.lockPowerOffRequested = false;
    }

    // Avoid startup lock when using dms-greeter (#2952)
    function freshGreeterLogin() {
        const authTime = Number(Quickshell.env("DMS_GREETER_AUTH_TIME") || 0);
        if (!authTime)
            return false;
        return (Date.now() / 1000 - authTime) < 120;
    }

    Component.onCompleted: {
        IdleService.lockComponent = this;
        IdleService.isSessionLockSecure = sessionLock.secure;
        if (SettingsData.lockAtStartup && !freshGreeterLogin()) {
            lock();
            return;
        }
        // A shell restarted into a locked session: after a logind Unlock
        // ignored for a lock it started, only lockedHint still says locked,
        // and the state can arrive before this module's Connections exist.
        if (SessionService.locked || SessionService.lockedHint)
            followLoginctlLock();
    }

    function notifyLockedHint(locked: bool) {
        if (!SettingsData.loginctlLockIntegration || !DMSService.isConnected)
            return;
        DMSService.setLockedHint(locked, () => {});
    }

    function notifyLoginctl(lockAction: bool) {
        if (!SettingsData.loginctlLockIntegration || !DMSService.isConnected)
            return;
        if (lockAction)
            DMSService.lockSession(() => {});
        else
            DMSService.unlockSession(() => {});
    }

    function spawnCustomLocker() {
        log.info("Handing the lock to the custom lock command instead of the session lock");
        IdleService.lockPowerOffRequested = false;
        Quickshell.execDetached(["sh", "-c", SettingsData.customPowerActionLock]);
        // The custom locker manages its own surface; DMS never engages
        // WlSessionLock here, so isShellLocked stays false and the fade
        // overlay would never be dismissed. Hand off by dismissing it now.
        IdleService.dismissFadeToLock();
        customLockerSpawned = true;
    }

    function handleLoginctlCustomLock(): bool {
        if (!(SettingsData.customPowerActionLock?.length > 0))
            return false;
        if (!customLockerSpawned)
            spawnCustomLocker();
        return true;
    }

    function followLoginctlLock() {
        if (shouldLock || pendingLock)
            return;
        if (handleLoginctlCustomLock())
            return;
        if (!SessionService.active && SessionService.loginctlAvailable && SettingsData.loginctlLockIntegration) {
            pendingLock = true;
            lockInitiatedLocally = false;
            return;
        }
        lockInitiatedLocally = false;
        lockPowerOffArmed = powerOffOnLock;
        shouldLock = true;
    }

    function resetLockRetry() {
        lockRetryAttempts = 0;
        lockRetryPending = false;
        lockRetryTimer.stop();
    }

    function handleLockLost() {
        if (lockRetryAttempts >= maxLockRetries) {
            log.error("Compositor refused session lock", maxLockRetries, "times - resetting lock state");
            forceReset();
            return;
        }
        lockRetryAttempts++;
        lockRetryPending = true;
        lockRetryTimer.restart();
        log.warn("Session lock lost while lock requested - retry", lockRetryAttempts, "/", maxLockRetries);
    }

    function lock() {
        if (SettingsData.customPowerActionLock?.length > 0) {
            spawnCustomLocker();
            return;
        }
        if (shouldLock || pendingLock)
            return;

        resetLockRetry();
        lockInitiatedLocally = true;
        lockPowerOffArmed = powerOffOnLock;

        if (!SessionService.active && SessionService.loginctlAvailable && SettingsData.loginctlLockIntegration) {
            pendingLock = true;
            notifyLoginctl(true);
            return;
        }

        shouldLock = true;
        notifyLoginctl(true);
    }

    function lockAndOutputsOff() {
        IdleService.lockPowerOffRequested = true;
        if (sessionLock.secure) {
            beginPowerOff();
            return;
        }
        lockPowerOffArmed = true;
        lock();
    }

    // Fade the lock content out, then drop the surface. The desktop itself
    // still appears in one frame: labwc paints black behind the lock surface.
    function beginUnlock() {
        if (!shouldLock || unlockFading)
            return;
        if (unlockFadeDuration <= 0) {
            unlock();
            return;
        }
        unlockFading = true;
        // Mapped while still locked: labwc raises session_lock_tree above the
        // overlay layer (output.c), so the curtain only shows once the lock
        // surface is gone - which is what keeps the reveal from flashing.
        unlockCurtainInstant = true;
        unlockCurtainOpacity = 1;
        unlockCurtain = true;
        unlockFadeTimer.restart();
    }

    function unlock() {
        if (!shouldLock)
            return;
        resetLockRetry();
        lockInitiatedLocally = false;
        notifyLoginctl(false);
        shouldLock = false;
    }

    function forceReset() {
        lockInitiatedLocally = false;
        pendingLock = false;
        shouldLock = false;
        customLockerSpawned = false;
        resetLockRetry();
        resetPowerOffFade();
        IdleService.lockPowerOffRequested = false;
    }

    function activate() {
        lock();
    }

    Connections {
        target: SessionService

        function onSessionLocked() {
            root.followLoginctlLock();
        }

        function onSessionUnlocked() {
            customLockerSpawned = false;
            if (AdminPolicy.disableLogindUnlock)
                return;
            if (pendingLock) {
                pendingLock = false;
                lockInitiatedLocally = false;
                return;
            }
            if (!shouldLock || lockInitiatedLocally)
                return;
            shouldLock = false;
        }

        function onSessionResumed() {
            if (!shouldLock || sessionLock.locked)
                return;
            resumeRelockTimer.restart();
        }

        function onLockEditorRequested() {
            if (shouldLock)
                return;
            demoWindow.showDemo();
        }

        function onGreeterEditorRequested() {
            if (shouldLock)
                return;
            demoWindow.showDemo(true);
        }

        function onLoginctlStateChanged() {
            if (!SessionService.active || !pendingLock)
                return;
            pendingLock = false;
            lockInitiatedLocally = true;
            lockPowerOffArmed = powerOffOnLock;
            shouldLock = true;
        }
    }

    Connections {
        target: IdleService

        function onLockRequested() {
            lock();
        }

        function onMonitorsOffChanged() {
            if (!IdleService.monitorsOff)
                root.resetPowerOffFade();
        }
    }

    Pam {
        id: sharedPam
        lockSecured: root.shouldLock && sessionLock.secure
        buffer: root.sharedPasswordBuffer
        onUnlockRequested: root.beginUnlock()
    }

    WlSessionLock {
        id: sessionLock

        locked: shouldLock && !lockRetryPending

        WlSessionLockSurface {
            id: lockSurface

            property string currentScreenName: screen?.name ?? ""
            property bool isActiveScreen: {
                if (Quickshell.screens.length <= 1)
                    return true;
                const screens = SettingsData.getFilteredScreens("lockScreen");
                return screens.length === 0 || screens.includes(screen);
            }

            readonly property bool showBlurredInactive: {
                if (isActiveScreen || !SettingsData.lockScreenBlurInactiveBackground)
                    return false;
                if (SettingsData.lockScreenWallpaperPath !== "")
                    return true;
                const wallpaper = SessionData.getMonitorWallpaperImage(currentScreenName);
                return !!wallpaper && !wallpaper.startsWith("#");
            }

            color: isActiveScreen ? "transparent" : SettingsData.lockScreenInactiveColor

            Loader {
                anchors.fill: parent
                active: lockSurface.showBlurredInactive
                asynchronous: false
                sourceComponent: LockScreenBackground {
                    screenName: lockSurface.currentScreenName
                }
            }

            LockSurface {
                anchors.fill: parent
                visible: lockSurface.isActiveScreen
                lock: sessionLock
                pam: sharedPam
                sharedPasswordBuffer: root.sharedPasswordBuffer
                inputRevealed: root.inputRevealed
                onInputRevealRequested: revealed => root.inputRevealed = revealed
                screenName: lockSurface.currentScreenName
                isLocked: shouldLock
                fadingOut: root.unlockFading
                onUnlockRequested: root.beginUnlock()
                onPasswordChanged: newPassword => {
                    root.sharedPasswordBuffer = newPassword;
                }
            }

            Rectangle {
                anchors.fill: parent
                color: "black"
                opacity: root.powerOffFadeTarget
                visible: opacity > 0 || powerOffFadeTimer.running

                Behavior on opacity {
                    enabled: !root.powerOffFadeInstant
                    NumberAnimation {
                        duration: SettingsData.fadeToDpmsGracePeriod * 1000
                        easing.type: Easing.OutCubic
                    }
                }

                MouseArea {
                    property real baselineX: -1
                    property real baselineY: -1

                    anchors.fill: parent
                    enabled: powerOffFadeTimer.running
                    hoverEnabled: enabled
                    onEnabledChanged: {
                        baselineX = -1;
                        baselineY = -1;
                    }
                    onPressed: root.cancelPowerOffFade()
                    onWheel: root.cancelPowerOffFade()
                    onPositionChanged: mouse => {
                        if (baselineX < 0) {
                            baselineX = mouse.x;
                            baselineY = mouse.y;
                            return;
                        }
                        if (Math.abs(mouse.x - baselineX) < 5 && Math.abs(mouse.y - baselineY) < 5)
                            return;
                        root.cancelPowerOffFade();
                    }
                }
            }
        }
    }

    Connections {
        target: sessionLock

        function onSecureChanged() {
            IdleService.isSessionLockSecure = sessionLock.secure;
            notifyLockedHint(sessionLock.secure);
            if (!sessionLock.secure)
                return;
            SessionService.onSessionLockSecured();
            IdleService.dismissFadeToLock();
            lockRetryAttempts = 0;
            pendingLock = false;
            if (lockPowerOffArmed && powerOffOnLock)
                beginPowerOff();
            lockPowerOffArmed = false;
        }

        function onLockedChanged() {
            if (sessionLock.locked)
                return;
            if (shouldLock && (IdleService.monitorsOff || lockPowerOffArmed || IdleService.lockPowerOffRequested))
                return;
            resetPowerOffFade();
            if (IdleService.monitorsOff) {
                IdleService.monitorsOff = false;
                CompositorService.powerOnMonitors();
            }
            IdleService.lockPowerOffRequested = false;
            if (shouldLock && !lockRetryPending)
                handleLockLost();
        }
    }

    Variants {
        model: root.unlockCurtain ? Quickshell.screens : []

        PanelWindow {
            required property var modelData

            screen: modelData
            color: "transparent"
            // Input must reach the desktop underneath while the curtain fades.
            mask: Region {}

            WlrLayershell.layer: WlrLayershell.Overlay
            WlrLayershell.namespace: "dms:unlock-curtain"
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
                opacity: root.unlockCurtainOpacity

                Behavior on opacity {
                    enabled: !root.unlockCurtainInstant
                    NumberAnimation {
                        duration: root.unlockRevealDuration
                        easing.type: Easing.OutCubic
                    }
                }
            }
        }
    }

    LockScreenDemo {
        id: demoWindow
    }

    IpcHandler {
        target: "lock"

        function lock() {
            root.lock();
        }

        function lockAndOutputsOff() {
            root.lockAndOutputsOff();
        }

        function unlock() {
            if (AdminPolicy.disableLockIpcUnlock)
                return;
            root.unlock();
        }

        function forceReset() {
            if (AdminPolicy.disableLockIpcUnlock)
                return;
            root.forceReset();
        }

        function demo() {
            if (AdminPolicy.disableLockIpcUnlock)
                return;
            demoWindow.showDemo();
        }

        function isLocked(): bool {
            return sessionLock.secure;
        }

        function status(): string {
            return JSON.stringify({
                shouldLock: root.shouldLock,
                sessionLockLocked: sessionLock.locked,
                sessionLockSecure: sessionLock.secure,
                lockRetryAttempts: root.lockRetryAttempts,
                lockInitiatedLocally: root.lockInitiatedLocally,
                pendingLock: root.pendingLock,
                customLocker: SettingsData.customPowerActionLock?.length > 0,
                customLockerSpawned: root.customLockerSpawned,
                loginctlLocked: SessionService.locked,
                loginctlActive: SessionService.active
            });
        }
    }

    Timer {
        id: powerOffFadeTimer
        interval: SettingsData.fadeToDpmsGracePeriod * 1000
        repeat: false
        onTriggered: root.applyMonitorsOff()
    }

    IdleMonitor {
        timeout: 1
        respectInhibitors: false
        enabled: powerOffFadeTimer.running
        onIsIdleChanged: {
            if (isIdle)
                return;
            if (!powerOffFadeTimer.running)
                return;
            root.cancelPowerOffFade();
        }
    }

    Timer {
        id: unlockFadeTimer
        interval: root.unlockFadeDuration
        repeat: false
        onTriggered: {
            root.unlock();
            unlockHoldTimer.restart();
        }
    }

    Timer {
        id: unlockHoldTimer
        interval: root.unlockHoldDuration
        repeat: false
        onTriggered: {
            root.unlockCurtainInstant = false;
            root.unlockCurtainOpacity = 0;
            unlockRevealTimer.restart();
        }
    }

    Timer {
        id: unlockRevealTimer
        interval: root.unlockRevealDuration
        repeat: false
        onTriggered: root.unlockCurtain = false
    }

    Timer {
        id: lockRetryTimer
        interval: Timing.settleSlow
        repeat: false
        onTriggered: root.lockRetryPending = false
    }

    Timer {
        id: resumeRelockTimer
        interval: Timing.settleSlow
        repeat: false
        onTriggered: {
            if (!root.shouldLock || sessionLock.locked)
                return;
            if (IdleService.monitorsOff || root.lockPowerOffArmed || IdleService.lockPowerOffRequested)
                return;
            root.log.warn("Session lock dead after resume - re-locking");
            root.resetLockRetry();
            root.lockRetryPending = true;
            root.lockRetryPending = false;
        }
    }

    Timer {
        id: dpmsReapplyTimer
        interval: Timing.settleShort
        repeat: false
        onTriggered: IdleService.reapplyDpmsIfNeeded()
    }
}
