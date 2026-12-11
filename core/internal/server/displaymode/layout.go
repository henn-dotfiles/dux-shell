package displaymode

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/duxlabs-dev/dux-shell/core/internal/server/wlroutput"
)

type position struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
}

// entry is one output in a saved layout. The format predates this package (the
// display-mode script wrote it) and phone-display reads it too.
type entry struct {
	ID           string    `json:"id"`
	Enabled      bool      `json:"enabled"`
	Mode         *string   `json:"mode"`
	Position     *position `json:"position"`
	Transform    *string   `json:"transform"`
	Scale        *float64  `json:"scale"`
	AdaptiveSync *bool     `json:"adaptive_sync"`
}

// Indexed by wl_output.transform.
var transforms = []string{"normal", "90", "180", "270", "flipped", "flipped-90", "flipped-180", "flipped-270"}

// head is an output and the configuration it should get.
type head struct {
	out       wlroutput.Output
	enabled   bool
	mode      *wlroutput.OutputMode
	x, y      int32
	transform int32
	scale     float64
	sync      uint32
	// Mirrors the panel, so it has no place in the layout
	mirror bool
}

func headsOf(st wlroutput.State) []*head {
	heads := make([]*head, 0, len(st.Outputs))
	for _, o := range st.Outputs {
		heads = append(heads, &head{
			out: o, enabled: o.Enabled, mode: o.CurrentMode, x: o.X, y: o.Y,
			transform: o.Transform, scale: o.Scale, sync: o.AdaptiveSync,
		})
	}
	// Real monitors before virtual outputs, which have no make.
	slices.SortFunc(heads, func(a, b *head) int {
		if (a.out.Make == "") != (b.out.Make == "") {
			return cmp.Compare(b.out.Make, a.out.Make)
		}
		return cmp.Compare(a.out.Name, b.out.Name)
	})
	return heads
}

func (h *head) internal() bool {
	for _, prefix := range []string{"eDP", "LVDS", "DSI"} {
		if strings.HasPrefix(h.out.Name, prefix) {
			return true
		}
	}
	return false
}

func panelOf(heads []*head) *head {
	for _, h := range heads {
		if h.internal() {
			return h
		}
	}
	return nil
}

func externalsOf(heads []*head) []*head {
	return slices.DeleteFunc(slices.Clone(heads), (*head).internal)
}

// externalOf returns the external output that modes and placement apply to: one
// that mirrors only if none extends.
func externalOf(heads []*head) *head {
	var mirror *head
	for _, h := range externalsOf(heads) {
		switch {
		case !h.enabled:
		case !h.mirror:
			return h
		case mirror == nil:
			mirror = h
		}
	}
	return mirror
}

func orNull(s string) string {
	if s == "" {
		return "null"
	}
	return s
}

func monitorID(o wlroutput.Output) string {
	return orNull(o.Make) + "-" + orNull(o.Model) + "-" + orNull(o.SerialNumber)
}

func monitorSet(st wlroutput.State) string {
	ids := make([]string, 0, len(st.Outputs))
	for _, o := range st.Outputs {
		ids = append(ids, monitorID(o))
	}
	slices.Sort(ids)
	return strings.Join(ids, "+")
}

// fileName replaces every byte outside [A-Za-z0-9] and extra with "_".
func fileName(s, extra string) string {
	b := []byte(s)
	for i, c := range b {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && strings.IndexByte(extra, c) < 0 {
			b[i] = '_'
		}
	}
	return string(b)
}

func (m *Manager) layoutFile(st wlroutput.State) string {
	return filepath.Join(m.stateDir, "layout-"+fileName(monitorSet(st), "._+-")+".json")
}

func (m *Manager) modeFile(o wlroutput.Output) string {
	return filepath.Join(m.stateDir, fileName(monitorID(o), "._-"))
}

func (m *Manager) placementFile(o wlroutput.Output) string {
	return m.modeFile(o) + ".placement"
}

func readText(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimSpace(string(data))
}

// writeFile replaces the file in one step, so a crash can't truncate it.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readLayout(path string) []entry {
	var saved []entry
	if json.Unmarshal([]byte(readText(path)), &saved) != nil {
		return nil
	}
	return saved
}

func modeID(mode wlroutput.OutputMode) string {
	return fmt.Sprintf("%dx%d@%sHz", mode.Width, mode.Height, strconv.FormatFloat(float64(mode.Refresh)/1000, 'f', -1, 64))
}

func findMode(o wlroutput.Output, id string) *wlroutput.OutputMode {
	for i := range o.Modes {
		if modeID(o.Modes[i]) == id {
			return &o.Modes[i]
		}
	}
	return nil
}

func (h *head) entry() entry {
	e := entry{
		ID: monitorID(h.out), Enabled: h.enabled, Position: &position{h.x, h.y},
		Transform: &transforms[int(h.transform)&7],
	}
	if h.mode != nil {
		id := modeID(*h.mode)
		e.Mode = &id
	}
	if h.scale > 0 {
		e.Scale = &h.scale
	}
	if h.out.AdaptiveSyncSupported {
		on := h.sync != 0
		e.AdaptiveSync = &on
	}
	return e
}

func entriesOf(heads []*head) []entry {
	entries := make([]entry, 0, len(heads))
	for _, h := range heads {
		entries = append(entries, h.entry())
	}
	return entries
}

// applyEntries writes a saved layout into heads and reports whether it can be
// used: it knows one of the outputs and leaves one on. Outputs it doesn't know
// stay as they are. With force, outputs saved as off come on too.
func applyEntries(heads []*head, saved []entry, force bool) bool {
	wanted := make(map[*head]entry)
	on := false
	saved = slices.Clone(saved)
	for _, h := range heads {
		// Changing an output that mirrors would end the mirror.
		if h.mirror {
			continue
		}
		i := slices.IndexFunc(saved, func(e entry) bool { return e.ID == monitorID(h.out) })
		if i < 0 {
			continue
		}
		wanted[h] = saved[i]
		on = on || saved[i].Enabled || force
		// Identical monitors share an ID, so each entry counts once.
		saved = slices.Delete(saved, i, i+1)
	}
	if !on {
		return false
	}
	for h, e := range wanted {
		h.enabled = e.Enabled || force
		if e.Mode != nil {
			if mode := findMode(h.out, *e.Mode); mode != nil {
				h.mode = mode
			}
		}
		if e.Position != nil {
			h.x, h.y = e.Position.X, e.Position.Y
		}
		if e.Transform != nil {
			if i := slices.Index(transforms, *e.Transform); i >= 0 {
				h.transform = int32(i)
			}
		}
		if e.Scale != nil && *e.Scale > 0 {
			h.scale = *e.Scale
		}
		if e.AdaptiveSync != nil {
			h.sync = 0
			if *e.AdaptiveSync {
				h.sync = 1
			}
		}
	}
	return true
}

func (h *head) logicalSize() (int32, int32) {
	mode := h.usableMode()
	if mode == nil || h.scale <= 0 {
		return 0, 0
	}
	w := int32(math.Round(float64(mode.Width) / h.scale))
	ht := int32(math.Round(float64(mode.Height) / h.scale))
	if h.transform&1 == 1 {
		return ht, w
	}
	return w, ht
}

// usableMode is the mode to set: an output that was off may not have one.
func (h *head) usableMode() *wlroutput.OutputMode {
	if h.mode != nil || len(h.out.Modes) == 0 {
		return h.mode
	}
	for i := range h.out.Modes {
		if h.out.Modes[i].Preferred {
			return &h.out.Modes[i]
		}
	}
	return &h.out.Modes[0]
}

// place puts the external output next to the panel. Coordinates stay positive,
// so for left and above the panel moves instead of the external output.
func place(heads []*head, where string) {
	panel, ext := panelOf(heads), externalOf(heads)
	if ext == nil || ext.mirror {
		return
	}
	if panel == nil || !panel.enabled {
		connect(heads, ext)
		return
	}
	panel.x, panel.y, ext.x, ext.y = 0, 0, 0, 0
	switch where {
	case "left":
		panel.x, _ = ext.logicalSize()
	case "above":
		_, panel.y = ext.logicalSize()
	default:
		ext.x, _ = panel.logicalSize()
	}
	connect(heads, panel, ext)
}

func (h *head) overlaps(o *head) bool {
	w, ht := h.logicalSize()
	ow, oht := o.logicalSize()
	return h.x < o.x+ow && o.x < h.x+w && h.y < o.y+oht && o.y < h.y+ht
}

func (h *head) touches(o *head) bool {
	w, ht := h.logicalSize()
	ow, oht := o.logicalSize()
	return h.x <= o.x+ow && o.x <= h.x+w && h.y <= o.y+oht && o.y <= h.y+ht
}

// tidy reports whether the pointer can reach every output and none overlap.
func tidy(heads []*head) bool {
	var left []*head
	for _, h := range heads {
		if h.enabled && !h.mirror {
			left = append(left, h)
		}
	}
	for i, h := range left {
		if slices.ContainsFunc(left[i+1:], h.overlaps) {
			return false
		}
	}
	if len(left) == 0 {
		return true
	}
	reached := left[:1:1]
	left = slices.Clone(left[1:])
	for i := 0; i < len(reached); i++ {
		for j := len(left) - 1; j >= 0; j-- {
			if reached[i].touches(left[j]) {
				reached = append(reached, left[j])
				left = slices.Delete(left, j, j+1)
			}
		}
	}
	return len(left) == 0
}

// connect makes the pointer reach every output: one that overlaps the others or
// touches none of them goes to their right. The fixed outputs stay.
func connect(heads []*head, fixed ...*head) {
	var placed, left []*head
	for _, h := range heads {
		switch {
		case !h.enabled || h.mirror:
		case slices.Contains(fixed, h):
			placed = append(placed, h)
		default:
			left = append(left, h)
		}
	}
	for len(left) > 0 {
		i := slices.IndexFunc(left, func(h *head) bool {
			return len(placed) == 0 || slices.ContainsFunc(placed, h.touches) && !slices.ContainsFunc(placed, h.overlaps)
		})
		if i < 0 {
			i = 0
			end := slices.MaxFunc(placed, func(a, b *head) int { return cmp.Compare(a.right(), b.right()) })
			left[i].x, left[i].y = end.right(), end.y
		}
		placed = append(placed, left[i])
		left = slices.Delete(left, i, i+1)
	}
}

func (h *head) right() int32 {
	w, _ := h.logicalSize()
	return h.x + w
}

func (h *head) config() wlroutput.HeadConfig {
	cfg := wlroutput.HeadConfig{Name: h.out.Name, Enabled: h.enabled}
	if !h.enabled {
		return cfg
	}
	if mode := h.usableMode(); mode != nil {
		cfg.ModeID = &mode.ID
	}
	cfg.Position = &struct{ X, Y int32 }{h.x, h.y}
	cfg.Transform = &h.transform
	if h.scale > 0 {
		cfg.Scale = &h.scale
	}
	if h.out.AdaptiveSyncSupported {
		cfg.AdaptiveSync = &h.sync
	}
	return cfg
}
