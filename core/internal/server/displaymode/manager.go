// Package displaymode switches between extend, mirror, internal only and
// external only on the henn labwc fork, and remembers display layouts per set
// of connected monitors.
//
// It configures outputs through the wlroutput manager and mirrors through the
// fork's zhenn_output_mirror_manager_v1. Without that protocol it does nothing.
package displaymode

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	wlclient "github.com/duxlabs-dev/dux-go/wayland/client"
	"github.com/duxlabs-dev/dux-shell/core/internal/log"
	"github.com/duxlabs-dev/dux-shell/core/internal/server/pubsub"
	"github.com/duxlabs-dev/dux-shell/core/internal/server/wlroutput"
)

const (
	Extend   = "extend"
	Mirror   = "mirror"
	Internal = "internal"
	External = "external"
	None     = "none"
	// Some external outputs mirror, others don't
	Custom = "custom"
	// Only for a single output
	Off = "off"
)

var (
	// Changes a monitor may not be able to show revert unless confirmed.
	revertDelay = 15 * time.Second
	// Monitor changes arrive in pieces, e.g. the name before the make.
	settleDelay = 500 * time.Millisecond

	errNoExternal = errors.New("no external display connected")
)

type State struct {
	Supported bool   `json:"supported"`
	Mode      string `json:"mode"`
	// The output that resolution, refresh rate and placement apply to
	External  string `json:"external"`
	Placement string `json:"placement"`
	// Resolution waiting for confirmation, and when it reverts (Unix ms)
	PendingMode string `json:"pendingMode"`
	RevertAt    int64  `json:"revertAt"`
	// The laptop screen, if any, then the external outputs
	Outputs []OutputState `json:"outputs"`
}

type OutputState struct {
	Name  string `json:"name"`
	Model string `json:"model"`
	// Extend, Mirror or Off
	Mode     string `json:"mode"`
	Internal bool   `json:"internal"`
}

func (h *head) state() OutputState {
	s := OutputState{Name: h.out.Name, Model: h.out.Model, Mode: Extend, Internal: h.internal()}
	switch {
	case !h.enabled:
		s.Mode = Off
	case h.mirror:
		s.Mode = Mirror
	}
	return s
}

// pending is a change waiting for confirmation. It is kept in a file too, so a
// restarted server reverts a change the old one could not.
type pending struct {
	Layout []entry `json:"layout"`
	Mode   string  `json:"mode"`
	timer  *time.Timer
	at     time.Time
}

type outputs interface {
	GetState() wlroutput.State
	ApplyConfiguration(heads []wlroutput.HeadConfig, test bool) error
	Subscribe(id string) chan wlroutput.State
	Unsubscribe(id string, ch chan wlroutput.State)
}

type mirrors interface {
	Available() bool
	Targets() []string
	Mirror(target, source string)
	Stop(target string)
}

type Manager struct {
	out      outputs
	mirrors  mirrors
	stateDir string
	runDir   string

	// Held while outputs are changed, so changes don't overlap.
	opMu sync.Mutex

	mu        sync.Mutex
	pending   *pending
	published State

	subscribers pubsub.Broker[State]
	dirty       chan struct{}
	stop        chan struct{}

	// Only used by run().
	settledSet string
	unsettled  bool
	panelOff   bool
}

func NewManager(display *wlclient.Display, poster Poster, out *wlroutput.Manager) (*Manager, error) {
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		state = filepath.Join(home, ".local", "state")
	}
	run := os.Getenv("XDG_RUNTIME_DIR")
	if run == "" {
		return nil, errors.New("XDG_RUNTIME_DIR is not set")
	}
	m := newManager(out, filepath.Join(state, "display-mode"), run)
	client, err := newMirrorClient(display, poster, m.markDirty)
	if err != nil {
		return nil, err
	}
	m.mirrors = client
	go m.run()
	return m, nil
}

func newManager(out outputs, stateDir, runDir string) *Manager {
	return &Manager{
		out: out, stateDir: stateDir, runDir: runDir,
		dirty: make(chan struct{}, 1), stop: make(chan struct{}),
	}
}

func (m *Manager) Close() {
	close(m.stop)
	m.subscribers.Close()
}

func (m *Manager) markDirty() {
	select {
	case m.dirty <- struct{}{}:
	default:
	}
}

func (m *Manager) Subscribe(id string) chan State { return m.subscribers.Subscribe(id) }

func (m *Manager) Unsubscribe(id string, ch chan State) { m.subscribers.Unsubscribe(id, ch) }

// heads returns the outputs and whether they mirror.
func (m *Manager) heads(st wlroutput.State) []*head {
	heads := headsOf(st)
	targets := m.mirrors.Targets()
	for _, h := range heads {
		h.mirror = h.enabled && slices.Contains(targets, h.out.Name)
	}
	return heads
}

func (m *Manager) GetState() State {
	if !m.mirrors.Available() {
		return State{Mode: None, Placement: "right"}
	}
	heads := m.heads(m.out.GetState())
	state := State{Supported: true, Mode: m.mode(heads), Placement: "right"}
	if ext := externalOf(heads); ext != nil {
		state.External = ext.out.Name
		state.Placement = m.placement(ext)
	}
	if panel := panelOf(heads); panel != nil {
		state.Outputs = append(state.Outputs, panel.state())
	}
	for _, h := range externalsOf(heads) {
		state.Outputs = append(state.Outputs, h.state())
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pending != nil && m.pending.Mode != "" {
		state.PendingMode = m.pending.Mode
		state.RevertAt = m.pending.at.UnixMilli()
	}
	return state
}

func (m *Manager) mode(heads []*head) string {
	panel, ext := panelOf(heads), externalOf(heads)
	switch {
	case len(externalsOf(heads)) == 0:
		return None
	case ext == nil:
		return Internal
	case panel != nil && !panel.enabled:
		return External
	case ext.mirror:
		return Mirror
	case slices.ContainsFunc(heads, func(h *head) bool { return h.mirror }):
		return Custom
	default:
		return Extend
	}
}

func (m *Manager) placement(ext *head) string {
	switch where := readText(m.placementFile(ext.out)); where {
	case "left", "above":
		return where
	default:
		return "right"
	}
}

func (m *Manager) publish() {
	state := m.GetState()
	m.mu.Lock()
	changed := !reflect.DeepEqual(state, m.published)
	m.published = state
	m.mu.Unlock()
	if changed {
		m.subscribers.Publish(state)
	}
}

func (m *Manager) run() {
	const id = "displaymode"
	states := m.out.Subscribe(id)
	defer m.out.Unsubscribe(id, states)
	settle := time.NewTimer(settleDelay)
	defer settle.Stop()
	for {
		select {
		case <-m.stop:
			return
		case _, ok := <-states:
			if !ok {
				return
			}
		case <-m.dirty:
		case <-settle.C:
			m.settle()
		}
		m.publish()
		if st := m.out.GetState(); m.mirrors.Available() {
			panel := panelOf(m.heads(st))
			if panel != nil && panel.enabled {
				m.panelOff = false
			} else if m.mode(m.heads(st)) == External {
				m.panelOff = true
			}
			// A monitor that goes and comes back, e.g. after suspend, lost
			// its layout too.
			if monitorSet(st) != m.settledSet {
				m.unsettled = true
				settle.Reset(settleDelay)
			}
		}
	}
}

// settle restores the layout of a new set of monitors.
func (m *Manager) settle() {
	st := m.out.GetState()
	set := monitorSet(st)
	if !m.mirrors.Available() || len(st.Outputs) == 0 || (set == m.settledSet && !m.unsettled) {
		return
	}
	first := m.settledSet == ""
	m.settledSet, m.unsettled = set, false

	m.opMu.Lock()
	defer m.opMu.Unlock()
	heads := m.heads(st)
	if panel := panelOf(heads); m.panelOff && panel != nil && externalOf(heads) == nil {
		// The only screen that was on is gone.
		panel.enabled = true
		m.restoreInto(st, heads, false)
		panel.enabled = true
		m.logError("turn the laptop screen on", m.apply(heads))
		return
	}
	if first {
		newSession := m.claimSession()
		if m.loadPending() {
			m.logError("revert", m.revert())
			return
		}
		// A shell restart must not undo the display mode.
		if !newSession {
			return
		}
	}
	if m.restoreInto(st, heads, false) {
		m.logError("restore the layout", m.apply(heads))
	}
}

func (m *Manager) logError(what string, err error) {
	if err != nil {
		log.Warnf("DisplayMode: failed to %s: %v", what, err)
	}
}

// claimSession reports whether this is the first server of the compositor
// session.
func (m *Manager) claimSession() bool {
	path := filepath.Join(m.runDir, "dms-display-mode-session")
	session := os.Getenv("LABWC_PID") + " " + os.Getenv("WAYLAND_DISPLAY")
	if readText(path) == strings.TrimSpace(session) {
		return false
	}
	m.logError("write the session marker", writeFile(path, []byte(session)))
	return true
}

// restoreInto writes the saved layout into heads, else the saved mode and
// placement of the external monitor. It reports whether anything was saved.
// With force, every output comes on.
func (m *Manager) restoreInto(st wlroutput.State, heads []*head, force bool) bool {
	if applyEntries(heads, readLayout(m.layoutFile(st)), force) {
		connect(heads, panelOf(heads))
		return true
	}
	if force {
		for _, h := range heads {
			h.enabled = true
		}
	}
	ext := externalOf(heads)
	if ext == nil {
		return force
	}
	mode := findMode(ext.out, readText(m.modeFile(ext.out)))
	_, err := os.Stat(m.placementFile(ext.out))
	if mode == nil && err != nil && !force {
		return false
	}
	if mode != nil {
		ext.mode = mode
	}
	place(heads, m.placement(ext))
	return true
}

// apply configures the outputs and waits until the new state has arrived.
func (m *Manager) apply(heads []*head) error {
	var configs []wlroutput.HeadConfig
	on := false
	for _, h := range heads {
		configs = append(configs, h.config())
		on = on || h.enabled
	}
	if !on {
		return errors.New("this would turn every display off")
	}
	var err error
	for range 3 {
		err = m.out.ApplyConfiguration(configs, false)
		if err == nil || !strings.Contains(err.Error(), "cancelled") {
			break
		}
		// The outputs changed meanwhile, so the new state is on its way.
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		return err
	}
	waitFor(func() bool {
		enabled := make(map[string]bool)
		for _, o := range m.out.GetState().Outputs {
			enabled[o.Name] = o.Enabled
		}
		for _, h := range heads {
			if enabled[h.out.Name] != h.enabled {
				return false
			}
		}
		return true
	})
	return nil
}

func waitFor(done func() bool) bool {
	for range 100 {
		if done() {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func (m *Manager) stopMirrors() {
	for _, target := range m.mirrors.Targets() {
		m.mirrors.Stop(target)
	}
	waitFor(func() bool { return len(m.mirrors.Targets()) == 0 })
}

// begin starts a change. The caller runs the returned function at the end.
func (m *Manager) begin() (wlroutput.State, []*head, func(), error) {
	if !m.mirrors.Available() {
		return wlroutput.State{}, nil, nil, errors.New("display modes need the henn labwc build")
	}
	m.opMu.Lock()
	st := m.out.GetState()
	return st, m.heads(st), func() {
		m.opMu.Unlock()
		m.publish()
	}, nil
}

// Set switches the display mode.
func (m *Manager) Set(mode string) error {
	st, heads, end, err := m.begin()
	if err != nil {
		return err
	}
	defer end()
	panel, externals := panelOf(heads), externalsOf(heads)
	if len(externals) == 0 {
		return errNoExternal
	}
	if panel == nil && mode != Extend {
		return errors.New("no laptop screen")
	}
	off := func(h *head) bool { return !h.enabled }
	someOff := false
	for _, h := range heads {
		someOff = someOff || off(h)
	}

	if mode == Mirror {
		if someOff {
			m.restoreInto(st, heads, true)
			if err := m.apply(heads); err != nil {
				return err
			}
		}
		for _, ext := range externals {
			m.mirrors.Mirror(ext.out.Name, panel.out.Name)
		}
		if !waitFor(func() bool { return len(m.mirrors.Targets()) == len(externals) }) {
			return errors.New("the compositor refused to mirror")
		}
		return nil
	}

	// Every mirror ends below.
	for _, h := range heads {
		h.mirror = false
	}
	switch mode {
	case Extend:
		m.restoreInto(st, heads, true)
	case Internal:
		panel.enabled = true
		for _, ext := range externals {
			ext.enabled = false
		}
	case External:
		if externalOf(heads) == nil {
			m.restoreInto(st, heads, true)
		}
		panel.enabled = false
		m.arrange(heads)
	default:
		return fmt.Errorf("unknown display mode: %s", mode)
	}
	m.stopMirrors()
	return m.apply(heads)
}

// SetOutput makes one external output extend, mirror the panel or turn off. The
// panel extends or turns off.
func (m *Manager) SetOutput(name, mode string) error {
	st, heads, end, err := m.begin()
	if err != nil {
		return err
	}
	defer end()
	if mode != Extend && mode != Mirror && mode != Off {
		return fmt.Errorf("unknown display mode: %s", mode)
	}
	panel := panelOf(heads)
	if panel != nil && panel.out.Name == name {
		return m.setPanel(st, heads, mode)
	}
	externals := externalsOf(heads)
	i := slices.IndexFunc(externals, func(h *head) bool { return h.out.Name == name })
	if i < 0 {
		return fmt.Errorf("unknown external display: %s", name)
	}
	ext := externals[i]
	if ext.state().Mode == mode && (mode != Mirror || panel != nil && panel.enabled) {
		return nil
	}
	if mode == Mirror && panel == nil {
		return errors.New("no laptop screen")
	}
	mirrors := func() bool { return slices.Contains(m.mirrors.Targets(), name) }

	if mode != Mirror {
		if ext.mirror {
			m.mirrors.Stop(name)
			waitFor(func() bool { return !mirrors() })
			ext.mirror = false
		}
		ext.enabled = mode == Extend
		m.arrange(heads)
		return m.apply(heads)
	}

	// Both have to be on first.
	if !ext.enabled || !panel.enabled {
		ext.enabled, panel.enabled = true, true
		m.arrange(heads)
		if err := m.apply(heads); err != nil {
			return err
		}
	}
	m.mirrors.Mirror(name, panel.out.Name)
	if !waitFor(mirrors) {
		return errors.New("the compositor refused to mirror")
	}
	// It left the layout, which may leave a gap.
	ext.mirror = true
	if tidy(heads) {
		return nil
	}
	m.arrange(heads)
	return m.apply(heads)
}

// setPanel turns the panel on or off and leaves the other outputs on or off.
func (m *Manager) setPanel(st wlroutput.State, heads []*head, mode string) error {
	panel := panelOf(heads)
	switch {
	case mode == Mirror:
		return errors.New("the laptop screen can't mirror itself")
	case panel.state().Mode == mode:
		return nil
	case mode == Off:
		if externalOf(heads) == nil {
			return errors.New("this would turn every display off")
		}
		// Mirrors have nothing left to show, so they extend.
		m.stopMirrors()
		for _, h := range heads {
			h.mirror = false
		}
		panel.enabled = false
	default:
		// Its saved place, without turning the others on.
		m.restoreInto(st, heads, true)
		for _, h := range heads {
			h.enabled = h.out.Enabled || h == panel
		}
	}
	m.arrange(heads)
	return m.apply(heads)
}

// arrange places the outputs anew if they overlap or have gaps.
func (m *Manager) arrange(heads []*head) {
	if ext := externalOf(heads); ext != nil && !tidy(heads) {
		place(heads, m.placement(ext))
	}
}

// Toggle switches between mirror and extend.
func (m *Manager) Toggle() error {
	if m.GetState().Mode == Mirror {
		return m.Set(Extend)
	}
	return m.Set(Mirror)
}

// SetPlacement puts the external output left of, above or right of the panel.
func (m *Manager) SetPlacement(where string) error {
	if where != "left" && where != "above" && where != "right" {
		return fmt.Errorf("unknown placement: %s", where)
	}
	_, heads, end, err := m.begin()
	if err != nil {
		return err
	}
	defer end()
	ext := externalOf(heads)
	if ext == nil {
		return errNoExternal
	}
	if err := writeFile(m.placementFile(ext.out), []byte(where)); err != nil {
		return err
	}
	// Moving a mirroring output would end the mirror. Extend places it later.
	if ext.mirror {
		return nil
	}
	place(heads, where)
	if err := m.apply(heads); err != nil {
		return err
	}
	return m.save(heads)
}

// SetPosition moves one output, in layout coordinates, and keeps the others
// reachable.
func (m *Manager) SetPosition(name string, x, y int32) error {
	_, heads, end, err := m.begin()
	if err != nil {
		return err
	}
	defer end()
	shown := slices.DeleteFunc(slices.Clone(heads), func(h *head) bool { return !h.enabled || h.mirror })
	i := slices.IndexFunc(shown, func(h *head) bool { return h.out.Name == name })
	if i < 0 {
		return fmt.Errorf("%s is not part of the layout", name)
	}
	moved := shown[i]
	moved.x, moved.y = x, y
	if slices.ContainsFunc(shown, func(h *head) bool { return h != moved && h.overlaps(moved) }) {
		return errors.New("displays can't overlap")
	}
	// The moved output gives way if it touches nothing.
	if anchor := slices.IndexFunc(shown, func(h *head) bool { return h != moved }); anchor >= 0 {
		connect(heads, shown[anchor])
	}
	minX, minY := moved.x, moved.y
	for _, h := range shown {
		minX, minY = min(minX, h.x), min(minY, h.y)
	}
	for _, h := range shown {
		h.x -= minX
		h.y -= minY
	}
	if err := m.apply(heads); err != nil {
		return err
	}
	return m.save(heads)
}

// SetMode sets the resolution and refresh rate of the external output. It
// reverts unless confirmed.
func (m *Manager) SetMode(id string) error {
	_, heads, end, err := m.begin()
	if err != nil {
		return err
	}
	defer end()
	ext := externalOf(heads)
	if ext == nil {
		return errNoExternal
	}
	mode := findMode(ext.out, id)
	if mode == nil {
		return fmt.Errorf("unknown mode: %s", id)
	}
	m.arm(heads, id)
	ext.mode = mode
	place(heads, m.placement(ext))
	if err := m.apply(heads); err != nil {
		m.logError("revert", m.revert())
		return err
	}
	return nil
}

// Arm makes the next layout change, made by Settings > Display, revert unless
// confirmed.
func (m *Manager) Arm() error {
	_, heads, end, err := m.begin()
	if err != nil {
		return err
	}
	defer end()
	m.arm(heads, "")
	return nil
}

// Confirm keeps the pending change and saves the layout.
func (m *Manager) Confirm() error {
	_, heads, end, err := m.begin()
	if err != nil {
		return err
	}
	defer end()
	p := m.takePending()
	if p == nil {
		return nil
	}
	if ext := externalOf(heads); ext != nil && p.Mode != "" {
		if err := writeFile(m.modeFile(ext.out), []byte(p.Mode)); err != nil {
			return err
		}
	}
	return m.save(heads)
}

// Revert undoes the pending change.
func (m *Manager) Revert() error {
	_, _, end, err := m.begin()
	if err != nil {
		return err
	}
	defer end()
	return m.revert()
}

func (m *Manager) pendingFile() string {
	return filepath.Join(m.runDir, "dms-display-mode-pending.json")
}

func (m *Manager) arm(heads []*head, mode string) {
	p := &pending{Layout: entriesOf(heads), Mode: mode, at: time.Now().Add(revertDelay)}
	// A second change before confirming still reverts to the first layout.
	if old := m.takePending(); old != nil {
		p.Layout = old.Layout
	}
	if data, err := json.Marshal(p); err == nil {
		m.logError("save the layout to revert to", writeFile(m.pendingFile(), data))
	}
	p.timer = time.AfterFunc(revertDelay, func() {
		m.opMu.Lock()
		defer m.publish()
		defer m.opMu.Unlock()
		m.mu.Lock()
		current := m.pending == p
		m.mu.Unlock()
		if current {
			m.logError("revert", m.revert())
		}
	})
	m.mu.Lock()
	m.pending = p
	m.mu.Unlock()
}

// loadPending takes over the pending change of a server that died.
func (m *Manager) loadPending() bool {
	var p pending
	if json.Unmarshal([]byte(readText(m.pendingFile())), &p) != nil {
		return false
	}
	m.mu.Lock()
	m.pending = &p
	m.mu.Unlock()
	return true
}

func (m *Manager) takePending() *pending {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.pending
	if p == nil {
		return nil
	}
	m.pending = nil
	if p.timer != nil {
		p.timer.Stop()
	}
	os.Remove(m.pendingFile())
	return p
}

func (m *Manager) revert() error {
	m.mu.Lock()
	p := m.pending
	m.mu.Unlock()
	if p == nil {
		return nil
	}
	// The file stays until the layout is back.
	defer m.takePending()
	heads := m.heads(m.out.GetState())
	if !applyEntries(heads, p.Layout, false) {
		return nil
	}
	return m.apply(heads)
}

// save remembers the layout for this set of monitors. Outputs that are off or
// mirror keep their last saved settings, so extending onto them restores them.
func (m *Manager) save(heads []*head) error {
	var st wlroutput.State
	for _, h := range heads {
		st.Outputs = append(st.Outputs, h.out)
	}
	path := m.layoutFile(st)
	entries := entriesOf(heads)
	for _, old := range readLayout(path) {
		for i := range entries {
			if entries[i].ID == old.ID && (heads[i].mirror || !heads[i].enabled) {
				old.Enabled = heads[i].enabled
				entries[i] = old
			}
		}
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	if err := writeFile(path, data); err != nil {
		return err
	}
	panel, ext := panelOf(heads), externalOf(heads)
	if panel == nil || !panel.enabled || ext == nil || ext.mirror {
		return nil
	}
	where := "right"
	if ext.x < panel.x {
		where = "left"
	} else if ext.y < panel.y {
		where = "above"
	}
	return writeFile(m.placementFile(ext.out), []byte(where))
}
