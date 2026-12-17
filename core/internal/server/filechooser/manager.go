// Package filechooser implements the xdg-desktop-portal FileChooser backend
// (org.freedesktop.impl.portal.FileChooser). Each portal call is forwarded to
// the shell as a filechooser.request event and blocks until the shell answers
// with filechooser.respond, the portal closes the request, or the shell goes away.
package filechooser

import (
	"errors"
	"net/url"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/duxlabs-dev/dux-go/syncmap"
	"github.com/duxlabs-dev/dux-shell/core/internal/log"
	"github.com/godbus/dbus/v5"
)

const (
	BusName      = "org.freedesktop.impl.portal.desktop.dms"
	objectPath   = "/org/freedesktop/portal/desktop"
	chooserIface = "org.freedesktop.impl.portal.FileChooser"
	requestIface = "org.freedesktop.impl.portal.Request"

	responseSuccess   uint32 = 0
	responseCancelled uint32 = 1
	responseOther     uint32 = 2

	// The shell re-dials its subscription whenever its service list changes
	// (opening the picker adds "files"), so a drop is not yet a shell exit.
	resubscribeGrace = 3 * time.Second
)

type result struct {
	paths    []string
	accepted bool
}

type Manager struct {
	conn        *dbus.Conn
	subscribers syncmap.Map[string, chan Request]
	pending     syncmap.Map[string, chan result]
	nextID      atomic.Uint64
	closeOnce   sync.Once
}

// NewManager claims the portal backend name on the session bus. It fails when
// another process already owns the name.
func NewManager() (*Manager, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	m := &Manager{conn: conn}
	if err := conn.Export(&chooser{m: m}, objectPath, chooserIface); err != nil {
		conn.Close()
		return nil, err
	}
	reply, err := conn.RequestName(BusName, dbus.NameFlagDoNotQueue)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		conn.Close()
		return nil, errors.New(BusName + " is already owned")
	}
	log.Infof("Claimed %s on session bus", BusName)
	return m, nil
}

func (m *Manager) Subscribe(id string) chan Request {
	ch := make(chan Request, 16)
	m.subscribers.Store(id, ch)
	return ch
}

func (m *Manager) Unsubscribe(id string) {
	if ch, ok := m.subscribers.LoadAndDelete(id); ok {
		close(ch)
	}
	if m.hasSubscribers() {
		return
	}
	time.AfterFunc(resubscribeGrace, func() {
		if !m.hasSubscribers() {
			m.cancelAll()
		}
	})
}

// Respond settles a pending request. It reports false when the id is unknown,
// for example because the portal already closed the request.
func (m *Manager) Respond(id string, paths []string, accepted bool) bool {
	ch, ok := m.pending.LoadAndDelete(id)
	if !ok {
		return false
	}
	ch <- result{paths: paths, accepted: accepted}
	return true
}

func (m *Manager) Close() {
	m.closeOnce.Do(func() {
		m.cancelAll()
		m.subscribers.Range(func(key string, ch chan Request) bool {
			close(ch)
			m.subscribers.Delete(key)
			return true
		})
		_, _ = m.conn.ReleaseName(BusName)
		m.conn.Close()
	})
}

func (m *Manager) hasSubscribers() bool {
	found := false
	m.subscribers.Range(func(string, chan Request) bool {
		found = true
		return false
	})
	return found
}

func (m *Manager) broadcast(req Request) {
	m.subscribers.Range(func(_ string, ch chan Request) bool {
		select {
		case ch <- req:
		default:
		}
		return true
	})
}

func (m *Manager) cancelAll() {
	m.pending.Range(func(id string, _ chan result) bool {
		m.Respond(id, nil, false)
		return true
	})
}

// run shows req in the shell and waits for the answer.
func (m *Manager) run(handle dbus.ObjectPath, req Request) (uint32, map[string]dbus.Variant, *dbus.Error) {
	empty := map[string]dbus.Variant{}
	if !m.hasSubscribers() {
		log.Warn("FileChooser: no shell connected, failing request")
		return responseOther, empty, nil
	}

	req.ID = strconv.FormatUint(m.nextID.Add(1), 10)
	ch := make(chan result, 1)
	m.pending.Store(req.ID, ch)

	if err := m.conn.Export(&requestObject{m: m, id: req.ID}, handle, requestIface); err != nil {
		log.Warnf("FileChooser: export request %s: %v", handle, err)
	} else {
		defer func() { _ = m.conn.Export(nil, handle, requestIface) }()
	}

	m.broadcast(req)
	res := <-ch
	if !res.accepted || len(res.paths) == 0 {
		return responseCancelled, empty, nil
	}
	uris := make([]string, len(res.paths))
	for i, p := range res.paths {
		uris[i] = (&url.URL{Scheme: "file", Path: p}).String()
	}
	return responseSuccess, map[string]dbus.Variant{"uris": dbus.MakeVariant(uris)}, nil
}

type chooser struct {
	m *Manager
}

func (c *chooser) OpenFile(handle dbus.ObjectPath, appID, parentWindow, title string, options map[string]dbus.Variant) (uint32, map[string]dbus.Variant, *dbus.Error) {
	req := parseOpenOptions(options)
	req.AppID, req.Title = appID, title
	return c.m.run(handle, req)
}

func (c *chooser) SaveFile(handle dbus.ObjectPath, appID, parentWindow, title string, options map[string]dbus.Variant) (uint32, map[string]dbus.Variant, *dbus.Error) {
	req := parseSaveOptions(options)
	req.AppID, req.Title = appID, title
	return c.m.run(handle, req)
}

type requestObject struct {
	m  *Manager
	id string
}

// Close is called by xdg-desktop-portal when the app drops the dialog.
func (r *requestObject) Close() *dbus.Error {
	if r.m.Respond(r.id, nil, false) {
		r.m.broadcast(Request{ID: r.id, Closed: true})
	}
	return nil
}
