# DMS 2.1.0 (henn)

This is upstream [dux-shell](https://github.com/duxlabs-dev/dux-shell) (DMS)
v2.1.0 with local patches. Each patch lives on its own `henn/<name>` branch,
and `henn/main` merges all of them on top of the upstream release.

| Branch | Patch |
|---|---|
| `henn/osd-volume-at-limit` | Show the volume OSD when a volume key hits 0% or 100% |
| `henn/labwc-current-workspace` | Current-workspace window filter on labwc |
| `henn/workspace-add-remove` | Add and delete workspaces from the workspace switcher |
| `henn/workspace-window-drop` | Drop app icons or windows on a workspace button to move them there |
| `henn/no-wall` | Reboot and power off without the "Broadcast message" wall text |
| `henn/snap-layouts` | Let plugins tile windows to labwc regions (snap layouts) |
| `henn/display-mode` | Settings > Display on labwc saves and reverts through the `display-mode` script, with extend/mirror/laptop/external modes |
| `henn/portal-filechooser` | Apps' file dialogs (xdg-desktop-portal FileChooser) use the DMS file browser, which gains a maximize toggle |
| `henn/lock-transition` | The lock screen fades in, and on unlock fades out through a short hold on black |
| `henn/session-fade-in` | The desktop fades in from black at the first shell start of a login session |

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
from this branch; the shell then always matches it:

```sh
git clone -b henn/main --recurse-submodules https://github.com/henn-dotfiles/dux-shell.git
cd dux-shell
GOTOOLCHAIN=auto make -C core dist ARCH=amd64 DIST_OSES=linux
sudo install -Dm755 core/bin/dms-linux-amd64 /opt/henn/bin/dms
```

[henn-dotfiles/desktop](https://github.com/henn-dotfiles/desktop) does this
and diverts `/usr/bin/dms` to the built binary.

## Updating

To move to a newer DMS release, rebase each patch branch onto the new tag,
then rebuild `henn/main` from the tag and merge the patch branches again:

```sh
git fetch https://github.com/duxlabs-dev/dux-shell.git --tags
git rebase --onto <new-tag> v2.1.0 henn/osd-volume-at-limit
git rebase --onto <new-tag> v2.1.0 henn/labwc-current-workspace
git rebase --onto <new-tag> v2.1.0 henn/workspace-add-remove
# stacked: <old-add-remove> is henn/workspace-add-remove before the rebase above
git rebase --onto henn/workspace-add-remove <old-add-remove> henn/workspace-window-drop
git rebase --onto <new-tag> v2.1.0 henn/no-wall
# stacked on the old henn/main (needs workspace-window-drop's protocol)
git rebase --onto henn/workspace-window-drop <old-main> henn/snap-layouts
git rebase --onto <new-tag> v2.1.0 henn/display-mode
git rebase --onto <new-tag> v2.1.0 henn/portal-filechooser
git checkout -B henn/main <new-tag>
git merge --no-ff henn/osd-volume-at-limit
git merge --no-ff henn/labwc-current-workspace
git merge --no-ff henn/workspace-add-remove
git merge --no-ff henn/workspace-window-drop
git merge --no-ff henn/no-wall
git merge --no-ff henn/snap-layouts
git merge --no-ff henn/display-mode
git merge --no-ff henn/portal-filechooser
```

Then add this file back to `henn/main`.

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

On labwc, when `~/.local/bin/display-mode` (from the dotfiles) is executable,
Settings > Display hands layouts to it. Apply runs `display-mode arm` first,
which snapshots the live layout and reverts it after 15 seconds on its own, so
a black screen recovers even if the shell dies. Confirm runs `display-mode
confirm`, which saves the layout per set of connected monitors; Revert runs
`display-mode revert`. The script restores the saved layout at login (labwc
autostart) and the shell asks it to on hotplug. DMS display profiles are hidden
and not auto-applied on labwc then. A Mode card switches between extend,
mirror, laptop only and external only. Other compositors are unchanged.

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
