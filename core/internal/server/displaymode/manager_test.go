package displaymode

import (
	"os"
	"path/filepath"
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

func (f *fakeMirrors) Available() bool         { return true }
func (f *fakeMirrors) Targets() []string       { return f.targets }
func (f *fakeMirrors) Mirror(target, _ string) { f.targets = []string{target} }
func (f *fakeMirrors) Stop(string)             { f.targets = nil }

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
