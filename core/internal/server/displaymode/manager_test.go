package displaymode

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/duxlabs-dev/dux-shell/core/internal/server/wlroutput"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeOutputs applies configurations like a compositor.
type fakeOutputs struct{ state wlroutput.State }

func (f *fakeOutputs) GetState() wlroutput.State {
	return wlroutput.State{Outputs: append([]wlroutput.Output(nil), f.state.Outputs...)}
}
func (f *fakeOutputs) Subscribe(string) chan wlroutput.State    { return make(chan wlroutput.State) }
func (f *fakeOutputs) Unsubscribe(string, chan wlroutput.State) {}
func (f *fakeOutputs) ApplyConfiguration(heads []wlroutput.HeadConfig, _ bool) error {
	for _, h := range heads {
		o := f.get(h.Name)
		o.Enabled = h.Enabled
		if !h.Enabled {
			continue
		}
		o.X, o.Y, o.Scale, o.Transform = h.Position.X, h.Position.Y, *h.Scale, *h.Transform
		for _, mode := range o.Modes {
			if mode.ID == *h.ModeID {
				o.CurrentMode = &mode
			}
		}
	}
	return nil
}

func (f *fakeOutputs) get(name string) *wlroutput.Output {
	for i := range f.state.Outputs {
		if f.state.Outputs[i].Name == name {
			return &f.state.Outputs[i]
		}
	}
	return nil
}

type fakeMirrors struct{ targets []string }

func (f *fakeMirrors) Available() bool   { return true }
func (f *fakeMirrors) Targets() []string { return f.targets }
func (f *fakeMirrors) Mirror(target, _ string) {
	if !slices.Contains(f.targets, target) {
		f.targets = append(f.targets, target)
	}
}
func (f *fakeMirrors) Stop(target string) {
	f.targets = slices.DeleteFunc(slices.Clone(f.targets), func(t string) bool { return t == target })
}

func setup(t *testing.T) (*Manager, *fakeOutputs) {
	t.Setenv("WAYLAND_DISPLAY", "wayland-test")
	full := wlroutput.OutputMode{Width: 1920, Height: 1080, Refresh: 119997, ID: 1}
	hd := wlroutput.OutputMode{Width: 1280, Height: 720, Refresh: 60000, ID: 2}
	out := &fakeOutputs{wlroutput.State{Outputs: []wlroutput.Output{
		{Name: "eDP-1", Make: "BOE", Model: "0x0C29", SerialNumber: "0x00000067", Enabled: true, Scale: 1, CurrentMode: &full, Modes: []wlroutput.OutputMode{full}},
		{Name: "HDMI-A-1", Make: "LG Electronics", Model: "LG FHD", SerialNumber: "510TFGC0T607", Enabled: true, X: 1920, Scale: 1, CurrentMode: &full, Modes: []wlroutput.OutputMode{full, hd}},
	}}}
	m := newManager(out, t.TempDir(), t.TempDir())
	m.mirrors = &fakeMirrors{}
	return m, out
}

func TestModes(t *testing.T) {
	m, out := setup(t)
	for _, mode := range []string{Mirror, Internal, External, Mirror, Extend, External, Internal, Extend} {
		require.NoError(t, m.Set(mode))
		assert.Equal(t, mode, m.GetState().Mode)
	}
	assert.Equal(t, int32(1920), out.get("HDMI-A-1").X)

	out.state.Outputs = out.state.Outputs[:1]
	assert.ErrorIs(t, m.Set(Internal), errNoExternal)
	assert.True(t, out.get("eDP-1").Enabled)
}

func TestPlacementSavesLayoutUnderTheScriptsNames(t *testing.T) {
	m, out := setup(t)
	require.NoError(t, m.SetPlacement("left"))
	assert.Equal(t, int32(1920), out.get("eDP-1").X)
	assert.Equal(t, "left", m.GetState().Placement)
	for _, name := range []string{"layout-BOE-0x0C29-0x00000067+LG_Electronics-LG_FHD-510TFGC0T607.json", "LG_Electronics-LG_FHD-510TFGC0T607.placement"} {
		assert.FileExists(t, filepath.Join(m.stateDir, name))
	}

	// Internal only, saved, must not lose the external display's settings.
	require.NoError(t, m.Set(Internal))
	require.NoError(t, m.Arm())
	require.NoError(t, m.Confirm())
	require.NoError(t, m.Set(Extend))
	assert.Equal(t, int32(1920), out.get("eDP-1").X)
}

func TestModeRevertsUnlessConfirmed(t *testing.T) {
	revertDelay = 30 * time.Millisecond
	t.Cleanup(func() { revertDelay = 15 * time.Second })
	m, out := setup(t)
	width := func() int32 { return out.GetState().Outputs[1].CurrentMode.Width }

	require.NoError(t, m.SetMode("1280x720@60Hz"))
	assert.Equal(t, "1280x720@60Hz", m.GetState().PendingMode)
	time.Sleep(200 * time.Millisecond)
	m.opMu.Lock()
	assert.Equal(t, int32(1920), width())
	m.opMu.Unlock()

	revertDelay = time.Hour
	require.NoError(t, m.SetMode("1280x720@60Hz"))
	require.NoError(t, m.Confirm())
	assert.Equal(t, int32(1280), width())
	assert.NoFileExists(t, m.pendingFile())
}

func TestSettle(t *testing.T) {
	m, out := setup(t)
	require.NoError(t, m.SetPlacement("above"))

	// Same session: a restarted server leaves the mode alone, but undoes a
	// change nobody confirmed.
	m.claimSession()
	require.NoError(t, m.Set(Internal))
	m.settle()
	assert.Equal(t, Internal, m.GetState().Mode)
	require.NoError(t, m.Set(Extend))
	require.NoError(t, m.SetMode("1280x720@60Hz"))
	dead := m
	m = newManager(out, dead.stateDir, dead.runDir)
	m.mirrors = dead.mirrors
	dead.pending.timer.Stop()
	m.settle()
	assert.Equal(t, int32(1920), out.get("HDMI-A-1").CurrentMode.Width)
	assert.NoFileExists(t, m.pendingFile())

	// New session: the saved layout comes back.
	require.NoError(t, os.Remove(filepath.Join(m.runDir, "dms-display-mode-session")))
	out.get("eDP-1").Y = 0
	m.settledSet = ""
	m.settle()
	assert.Equal(t, int32(1080), out.get("eDP-1").Y)

	// The external display goes away while the panel is off.
	require.NoError(t, m.Set(External))
	m.panelOff = true
	out.state.Outputs = out.state.Outputs[:1]
	m.settle()
	assert.True(t, out.get("eDP-1").Enabled)
}

func TestIdenticalMonitorsShareAnID(t *testing.T) {
	m, out := setup(t)
	for i := range out.state.Outputs {
		o := &out.state.Outputs[i]
		o.Make, o.Model, o.SerialNumber = "", "", ""
	}
	require.NoError(t, m.SetMode("1280x720@60Hz"))
	require.NoError(t, m.Revert())
	assert.Equal(t, int32(1920), out.get("HDMI-A-1").CurrentMode.Width)
	assert.Equal(t, int32(1920), out.get("HDMI-A-1").X)
}

func TestThirdOutputDoesNotOverlap(t *testing.T) {
	m, out := setup(t)
	full := wlroutput.OutputMode{Width: 2340, Height: 1080, Refresh: 60000, ID: 3}
	out.state.Outputs = append(out.state.Outputs, wlroutput.Output{
		Name: "PHONE", Scale: 1.5, Modes: []wlroutput.OutputMode{full},
	})
	for _, where := range []string{"left", "right"} {
		out.get("PHONE").X = 1920
		out.get("PHONE").Enabled = true
		require.NoError(t, m.SetPlacement(where))
		assert.Equal(t, int32(3840), out.get("PHONE").X, where)
	}

	// Off outputs come on next to the others too.
	require.NoError(t, m.Set(Internal))
	out.get("PHONE").X = 0
	require.NoError(t, os.RemoveAll(m.stateDir))
	require.NoError(t, m.Set(Extend))
	assert.True(t, out.get("PHONE").Enabled)
	assert.Equal(t, int32(3840), out.get("PHONE").X)
	assert.Equal(t, "HDMI-A-1", m.GetState().External)
}

func TestSetOutput(t *testing.T) {
	m, out := setup(t)
	full := wlroutput.OutputMode{Width: 1920, Height: 1080, Refresh: 60000, ID: 3}
	out.state.Outputs = append(out.state.Outputs, wlroutput.Output{
		Name: "PHONE", Enabled: true, X: 3840, Scale: 1, CurrentMode: &full, Modes: []wlroutput.OutputMode{full},
	})
	modes := func() map[string]string {
		byName := make(map[string]string)
		for _, o := range m.GetState().Outputs {
			if !o.Internal {
				byName[o.Name] = o.Mode
			}
		}
		return byName
	}

	// HDMI sat between the panel and the phone: the phone closes the gap.
	require.NoError(t, m.SetOutput("HDMI-A-1", Mirror))
	assert.Equal(t, map[string]string{"HDMI-A-1": Mirror, "PHONE": Extend}, modes())
	assert.Equal(t, Custom, m.GetState().Mode)
	assert.Equal(t, "PHONE", m.GetState().External)
	assert.Equal(t, int32(1920), out.get("PHONE").X)

	// Other changes don't touch the mirror.
	hdmi := *out.get("HDMI-A-1")
	require.NoError(t, m.SetPlacement("above"))
	require.NoError(t, m.SetOutput("PHONE", Off))
	require.NoError(t, m.SetOutput("PHONE", Extend))
	m.settledSet, m.unsettled = "other", true
	m.settle()
	assert.Equal(t, hdmi, *out.get("HDMI-A-1"))
	assert.Equal(t, map[string]string{"HDMI-A-1": Mirror, "PHONE": Extend}, modes())

	// Extending again leaves no overlap.
	require.NoError(t, m.SetOutput("HDMI-A-1", Extend))
	assert.Equal(t, Extend, m.GetState().Mode)
	assert.True(t, tidy(headsOf(out.GetState())))

	require.NoError(t, m.SetOutput("PHONE", Mirror))
	require.NoError(t, m.SetOutput("HDMI-A-1", Mirror))
	assert.Equal(t, Mirror, m.GetState().Mode)
	require.NoError(t, m.Set(Extend))
	assert.Equal(t, map[string]string{"HDMI-A-1": Extend, "PHONE": Extend}, modes())

	// Mirroring turns the laptop screen on.
	require.NoError(t, m.Set(External))
	require.NoError(t, m.SetOutput("PHONE", Mirror))
	assert.True(t, out.get("eDP-1").Enabled)
	assert.Error(t, m.SetOutput("eDP-1", Mirror))
	assert.Error(t, m.SetOutput("PHONE", "upside-down"))
}

func TestSetPosition(t *testing.T) {
	m, out := setup(t)
	full := wlroutput.OutputMode{Width: 1920, Height: 1080, Refresh: 60000, ID: 3}
	out.state.Outputs = append(out.state.Outputs, wlroutput.Output{
		Name: "PHONE", Enabled: true, X: 3840, Scale: 1, CurrentMode: &full, Modes: []wlroutput.OutputMode{full},
	})
	at := func(name string) [2]int32 { return [2]int32{out.get(name).X, out.get(name).Y} }

	// Negative coordinates are shifted back, and the layout is saved.
	require.NoError(t, m.SetPosition("PHONE", -1920, 0))
	assert.Equal(t, [2]int32{0, 0}, at("PHONE"))
	assert.Equal(t, [2]int32{1920, 0}, at("eDP-1"))
	assert.Equal(t, [2]int32{3840, 0}, at("HDMI-A-1"))
	assert.Len(t, readLayout(m.layoutFile(out.GetState())), 3)

	// Moving the one in the middle away doesn't strand another.
	require.NoError(t, m.SetPosition("eDP-1", 3840, 1080))
	assert.True(t, tidy(headsOf(out.GetState())))
	// Nor does dropping one far away.
	require.NoError(t, m.SetPosition("PHONE", 9000, 9000))
	assert.True(t, tidy(headsOf(out.GetState())))

	before := out.GetState()
	assert.Error(t, m.SetPosition("PHONE", at("eDP-1")[0]+5, at("eDP-1")[1]+5))
	assert.Equal(t, before, out.GetState())

	// A mirror takes no part, and its saved settings survive.
	require.NoError(t, m.SetOutput("HDMI-A-1", Mirror))
	require.NoError(t, m.SetPosition("PHONE", at("eDP-1")[0], at("eDP-1")[1]-1080))
	assert.Equal(t, Mirror, m.GetState().Outputs[1].Mode)
	assert.Error(t, m.SetPosition("HDMI-A-1", 0, 0))
	for _, e := range readLayout(m.layoutFile(out.GetState())) {
		assert.True(t, e.Enabled, e.ID)
	}
	require.NoError(t, m.Set(Extend))
	assert.True(t, tidy(headsOf(out.GetState())))
}

func TestPanelOff(t *testing.T) {
	m, out := setup(t)
	full := wlroutput.OutputMode{Width: 1920, Height: 1080, Refresh: 60000, ID: 3}
	// HDMI above the panel, the phone right of the panel: without it they don't touch.
	out.get("HDMI-A-1").X = 0
	out.get("eDP-1").X, out.get("eDP-1").Y = 212, 1080
	out.state.Outputs = append(out.state.Outputs, wlroutput.Output{
		Name: "PHONE", Enabled: true, X: 2132, Y: 1080, Scale: 1, CurrentMode: &full, Modes: []wlroutput.OutputMode{full},
	})
	require.NoError(t, m.save(m.heads(out.GetState())))
	before := out.GetState()

	for _, off := range []func() error{
		func() error { return m.SetOutput("eDP-1", Off) },
		func() error { return m.Set(External) },
	} {
		require.NoError(t, off())
		assert.Equal(t, External, m.GetState().Mode)
		assert.False(t, out.get("eDP-1").Enabled)
		assert.True(t, out.get("PHONE").Enabled)
		assert.True(t, tidy(headsOf(out.GetState())))

		// Back on, everything is where it was.
		require.NoError(t, m.SetOutput("eDP-1", Extend))
		assert.Equal(t, before, out.GetState())
	}

	// The other way round: an output that is off stays off, and the last one on
	// can't go off.
	require.NoError(t, m.SetOutput("PHONE", Off))
	require.NoError(t, m.SetOutput("eDP-1", Off))
	assert.Error(t, m.SetOutput("HDMI-A-1", Off))
	require.NoError(t, m.SetOutput("eDP-1", Extend))
	assert.False(t, out.get("PHONE").Enabled)

	// A mirror extends instead.
	require.NoError(t, m.SetOutput("HDMI-A-1", Mirror))
	require.NoError(t, m.SetOutput("eDP-1", Off))
	assert.Empty(t, m.mirrors.Targets())

	// The only output on goes away, another is connected but off.
	require.NoError(t, m.SetOutput("PHONE", Extend))
	require.NoError(t, m.SetOutput("HDMI-A-1", Off))
	m.settledSet, m.panelOff = "other", true
	out.state.Outputs = out.state.Outputs[:2]
	m.settle()
	assert.True(t, out.get("eDP-1").Enabled)
}
