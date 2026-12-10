package displaymode

import (
	"fmt"
	"sync"

	wlclient "github.com/duxlabs-dev/dux-go/wayland/client"
	"github.com/duxlabs-dev/dux-shell/core/internal/log"
	"github.com/duxlabs-dev/dux-shell/core/internal/proto/output_mirror"
)

type Poster interface {
	Post(fn func())
}

// mirrorClient talks to zhenn_output_mirror_manager_v1 on the shared Wayland
// connection.
type mirrorClient struct {
	poster  Poster
	changed func()

	mu      sync.Mutex
	manager *output_mirror.ZhennOutputMirrorManagerV1
	targets []string
}

func newMirrorClient(display *wlclient.Display, poster Poster, changed func()) (*mirrorClient, error) {
	c := &mirrorClient{poster: poster, changed: changed}
	registry, err := display.GetRegistry()
	if err != nil {
		return nil, fmt.Errorf("failed to get registry: %w", err)
	}
	registry.SetGlobalHandler(func(e wlclient.RegistryGlobalEvent) {
		if e.Interface != output_mirror.ZhennOutputMirrorManagerV1InterfaceName {
			return
		}
		manager := output_mirror.NewZhennOutputMirrorManagerV1(display.Context())
		var next []string
		manager.SetMirrorHandler(func(ev output_mirror.ZhennOutputMirrorManagerV1MirrorEvent) {
			next = append(next, ev.Target)
		})
		manager.SetDoneHandler(func(output_mirror.ZhennOutputMirrorManagerV1DoneEvent) {
			c.mu.Lock()
			c.targets, next = next, nil
			c.mu.Unlock()
			c.changed()
		})
		if err := registry.Bind(e.Name, e.Interface, 1, manager); err != nil {
			log.Errorf("DisplayMode: bind %s: %v", e.Interface, err)
			return
		}
		c.mu.Lock()
		c.manager = manager
		c.mu.Unlock()
		c.changed()
	})
	return c, nil
}

func (c *mirrorClient) get() *output_mirror.ZhennOutputMirrorManagerV1 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.manager
}

func (c *mirrorClient) Available() bool { return c.get() != nil }

// Targets returns the names of the outputs that mirror another one.
func (c *mirrorClient) Targets() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.targets
}

func (c *mirrorClient) Mirror(target, source string) {
	c.poster.Post(func() {
		if err := c.get().Mirror(target, source); err != nil {
			log.Warnf("DisplayMode: mirror: %v", err)
		}
	})
}

func (c *mirrorClient) Stop(target string) {
	c.poster.Post(func() {
		if err := c.get().Stop(target); err != nil {
			log.Warnf("DisplayMode: stop mirror: %v", err)
		}
	})
}
