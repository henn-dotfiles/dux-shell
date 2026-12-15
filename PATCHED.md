# DMS master (henn)

This is upstream [dux-shell](https://github.com/duxlabs-dev/dux-shell) (DMS)
master with local patches. Each patch lives on its own `henn/<name>` branch,
and `henn/main` merges all of them on top of upstream master.

| Branch | Patch |
|---|---|
| `henn/osd-volume-at-limit` | Show the volume OSD when a volume key hits 0% or 100% |
| `henn/labwc-current-workspace` | Current-workspace window filter on labwc |
| `henn/workspace-add-remove` | Add and delete workspaces from the workspace switcher |
| `henn/workspace-window-drop` | Drop app icons or windows on a workspace button to move them there |
| `henn/no-wall` | Reboot and power off without the "Broadcast message" wall text |
| `henn/snap-layouts` | Let plugins tile windows to labwc regions (snap layouts) |
| `henn/display-mode` | Extend, mirror, laptop only and external only on labwc, with layouts saved per set of monitors |
| `henn/portal-filechooser` | Apps' file dialogs (xdg-desktop-portal FileChooser) use the DMS file browser, which gains a maximize toggle |
| `henn/lock-transition` | The lock screen fades in, and on unlock fades out through a short hold on black |
| `henn/session-fade-in` | The desktop fades in from black at the first shell start of a login session |
| `henn/qt610-short-ident` | Don't name JavaScript identifiers `short` (Qt 6.10 reserves it in QML) |
| `henn/ac-max-refresh` | With "lower refresh rate on battery", plugging in goes to the highest refresh rate when no mode was saved |
| `henn/tray-icon-refresh` | Tray icons installed after their app started show up without a restart |
| `henn/greeter-wrapper-check` | `dms doctor` doesn't take a custom greeter launch script for the old wrapper |

## henn/osd-volume-at-limit

The volume OSD and the island only opened when the sink volume changed. At
100%, pressing volume up changes nothing, so no popup appeared. The patch adds
the `AudioService.sinkVolumeAtLimit` signal and opens the OSD and the island
on it.

## henn/labwc-current-workspace

On labwc, `CompositorService.filterCurrentWorkspace` returned every window,
so the "Current workspace" option of the running apps widget did nothing.
The henn labwc fork (`henn/foreign-toplevel-workspace`) only reports
foreign-toplevel outputs for windows on a shown workspace. The patch keeps
the windows that are on the bar's screen. With stock labwc it acts like the
"Current display" filter.

## henn/workspace-add-remove

The workspace switcher ends with a "+" pill, drawn like an inactive
workspace, that adds a workspace on the bar's output. Right-clicking a
workspace opens a menu with "Delete". It shows only when an ext-workspace
group allows creating workspaces, which the henn labwc fork
(`henn/dynamic-workspaces`) does; labwc moves the deleted workspace's
windows to the current one.

Quickshell 0.3.2 can't create workspaces and never sets
`Windowset.canRemove`, so `remove()` always refuses. Both requests go through
the server (`extworkspace.supported`, `extworkspace.create`,
`extworkspace.remove`), which sends them on a short-lived Wayland connection.
`core/internal/proto/ext_workspace` holds the generated ext-workspace-v1
bindings.

## henn/workspace-window-drop

Stacked on `henn/workspace-add-remove`. Needs the henn labwc fork
(`henn/toplevel-workspace-drop`), whose private
`zhenn_toplevel_workspace_manager_v1` moves a wlr-foreign-toplevel handle to
a named workspace and reports where a window move ended over a panel.

- Running Apps icons can be dragged onto a workspace button; the window (or
  every window of a grouped app) moves there.
- A window dragged by its titlebar and released on a workspace button moves
  there, back at its geometry from before the drag. The switcher converts
  the compositor position to Qt coordinates, which differ when Qt applies
  its own scale (e.g. `QT_FONT_DPI`).

The server (`core/internal/server/toplevelws`) keeps its own foreign-toplevel
handles on the shared Wayland connection and matches a Quickshell toplevel
by app id, title and creation order. Shell side:
`Services/ToplevelWorkspaceService.qml`.

## Install

The `dms` binary embeds the QML shell (`quickshell/`), so build the binary
from this branch; the shell then always matches it. DMS master no longer runs
`qs`: it dlopens `libdux-qt-base.so.0`, its quickshell fork (the
`dux-qt-base` submodule). `QTBASE=1` builds that and embeds it too:

```sh
git clone -b henn/main --recurse-submodules https://github.com/henn-dotfiles/dux-shell.git
cd dux-shell
CMAKE_BUILD_PARALLEL_LEVEL=8 GOTOOLCHAIN=auto make -C core build-distro QTBASE=1
sudo install -Dm755 core/bin/dms /opt/henn/bin/dms
```

[henn-dotfiles/desktop](https://github.com/henn-dotfiles/desktop) does this
and diverts `/usr/bin/dms` to the built binary.

## Updating

Rebase `henn/main`, with its merges, onto the new upstream master. That moves
every `henn/*` branch with it, stacked ones included:

```sh
git fetch upstream
git rebase --rebase-merges --update-refs --onto upstream/master <old-base> henn/main
git submodule update --init
```

## henn/no-wall

`systemctl reboot` and `systemctl poweroff` send a wall message ("The system
will reboot now!") to every tty, and it appears on the text console between
the shell exiting and the shutdown splash. They also re-enable logind's wall
messages through `SetWallMessage`, so `WallMessages=no` in logind.conf cannot
stop it. The patch makes `SessionService.powerManagerCommand()` pass
`--no-wall` for reboot, poweroff and halt. The loginctl path is unchanged.

## henn/snap-layouts

`ToplevelWorkspaceService.snapToplevel(toplevel, region)` tiles a window to
a labwc region through version 2 of zhenn_toplevel_workspace_manager_v1
(labwc `henn/snap-layouts`). The region is an rc.xml region name or
`@snap:x,y,width,height` in percent of the usable area.
`snapSupported` is true only when the compositor offers version 2.
With version 3, `toplevelMoved` and `toplevelMoveEnded` follow window
drags (`dragSupported`), so the picker can open at the top of the screen. The
server method is `toplevelws.snap`. The Window Snap plugin
(`~/dotfiles/.config/dms/plugins/windowSnap`) uses it for Windows 11 style
snap layouts and Snap Assist.

## henn/display-mode

Needs the henn labwc fork (`henn/output-mirror`), whose private
`zhenn_output_mirror_manager_v1` mirrors one output on another. Without it
nothing changes.

The server (`core/internal/server/displaymode`) switches between extend,
mirror, laptop only and external only. It saves the layout per set of
connected monitors in `~/.local/state/display-mode` and restores it at login
and on hotplug; a shell restart leaves the mode alone. If the external display
goes away while the laptop screen is off, the laptop screen comes back on.
Resolution and layout changes revert after 15 seconds unless confirmed. The
timer runs in the server, and the old layout is also in `XDG_RUNTIME_DIR`, so
a black screen recovers even if the shell or the server dies.

Shell side: `Services/DisplayModeService.qml`, the dialog
(`dms ipc call displayMode toggle`, also `set`, `status` and `toggleMirror`),
the "Display Mode" Control Center tile and a Mode card in Settings > Display,
which hides DMS display profiles and doesn't apply them. The dialog also
chooses which workspaces live on the external display, sets each display to
extend, mirror or off, and places them with the monitor canvas from Settings
(`displaymode.setOutput` and `displaymode.setPosition`).

labwc doesn't report the focused screen, so popups open on the laptop screen,
else on a real monitor (`CompositorService.mainScreen`).

## henn/portal-filechooser

The server owns `org.freedesktop.impl.portal.desktop.dms` on the session bus
and implements `OpenFile` and `SaveFile` of
`org.freedesktop.impl.portal.FileChooser`. Each call goes to the shell as a
`filechooser.request` event; the shell shows it in `FileBrowserSurfaceModal`
and answers with `filechooser.respond`. A portal `Close` or a shell disconnect
cancels the request. Only one filter applies (the current one, or the first),
MIME types map to known extensions, and `choices` and `SaveFiles` are not
supported. To use it, install `assets/dms.portal` to
`/usr/share/xdg-desktop-portal/portals/` and set
`org.freedesktop.impl.portal.FileChooser=dms;gtk` in the desktop's
`portals.conf`. File dialogs fail while DMS is not running.

The surface modal also gets a maximize button left of the close button, which
toggles full screen and is remembered per file browser bucket.

## henn/lock-transition

The lock surface mapped and unmapped in a single frame, so locking and
unlocking were hard cuts. `LockSurface` now fades its content in when the
surface maps and out again when PAM succeeds, and `Lock` holds the screen on
black for a moment before fading the desktop back in.

The reveal needs a surface that outlives the lock: labwc paints opaque black
behind the lock surface and raises `session_lock_tree` above every layer, so a
click-through black layer-shell window (`dms:unlock-curtain`) is mapped while
the session is still locked, and fades out once the lock surface is gone.
Unlocks that are not a local PAM success - IPC, logind, `forceReset` - stay
instant, and `reduceMotion` skips the sequence. The durations are the
`unlock*Duration` properties at the top of `Lock.qml` and
`LockSurface.fadeDuration`.

## henn/session-fade-in

The greeter hands the screen over black, and then every shell window - the
wallpaper, the bar, the dock - appeared in a single frame. `StartupFade` keeps
a click-through black layer-shell window (`dms:startup-curtain`) over each
screen from the shell's start until `shellReady`, then fades it out.

A marker in `XDG_RUNTIME_DIR` limits this to one fade per login session, so a
`dms restart` or a hot reload never blacks out a desktop that is already in
use, and an 8 s fallback drops the curtain if `shellReady` never arrives.

## henn/qt610-short-ident

In `.qml` files, Qt 6.10's lexer still reserves the old Java type words
(`short`, `char`, `int`, `long`, ...) as identifiers. Upstream's
`Modules/Sysmon/MonitorMetrics.qml` names a parameter `short`, fails to parse
("Unexpected token `reserved word'") and takes the whole bar down with it.
The patch renames those parameters and locals to `compact`. Object keys and
`.short` properties are left alone. Check a tree with
`find quickshell -name '*.qml' | xargs qmllint | grep '\[syntax\]'`.

## henn/tray-icon-refresh

A tray icon whose file was missing when it was first drawn stayed a
checkerboard: Qt Quick caches the image by its URL, and Qt's icon theme lookup
keeps missing the new file. dux-qt-base rescans its icon index when installed
applications change. The patch takes the icon's file from that index when Qt
can't find it, and appends `?rev=<iconIndexRevision>` to the other themed tray
icon URLs so they reload. An app that itself sends no icon isn't covered.

## henn/greeter-wrapper-check

`dms doctor` warned about a "pre-1.6 greeter wrapper script" whenever greetd's
command was any script. The old wrapper was itself named `dms-greeter`, so
only a script with that name gets the warning now.

## henn/vpn-add-button

Control Center details of built-in widgets (VPN, Printers, Tailscale) showed
only the close button: `PluginDetailShell` didn't forward the content's
`headerActions` to the header. It does now. The VPN detail also gets a `+`
button that opens Settings on a new WireGuard connection, and Import uses the
`upload_file` icon so the two don't look alike.

## henn/touchpad-toggle

labwc has no action to switch the touchpad off, and the touchpad OSD only
worked on niri. `dms ipc call touchpad toggle` flips the kernel's `inhibited`
switch of every touchpad and shows the touchpad OSD. A udev rule must make
`/sys/class/input/input*/inhibited` writable for the user.
