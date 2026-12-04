package filechooser

import (
	"mime"
	"path/filepath"
	"strings"

	"github.com/godbus/dbus/v5"
)

// Request is the event sent to the shell. Closed marks a request the portal
// cancelled, so the shell must close its dialog.
type Request struct {
	ID            string   `json:"id"`
	Mode          string   `json:"mode,omitempty"` // open, openFolder or save
	Title         string   `json:"title,omitempty"`
	AppID         string   `json:"appId,omitempty"`
	Multiple      bool     `json:"multiple,omitempty"`
	Filters       []string `json:"filters,omitempty"`
	CurrentName   string   `json:"currentName,omitempty"`
	CurrentFolder string   `json:"currentFolder,omitempty"`
	Closed        bool     `json:"closed,omitempty"`
}

// filter mirrors the portal's (sa(us)) filter: a name and (kind, pattern)
// pairs, where kind 0 is a glob and kind 1 a MIME type.
type filter struct {
	Name     string
	Patterns []struct {
		Kind    uint32
		Pattern string
	}
}

func parseOpenOptions(opts map[string]dbus.Variant) Request {
	req := Request{
		Mode:          "open",
		Multiple:      boolOption(opts, "multiple"),
		Filters:       globs(opts),
		CurrentFolder: pathOption(opts, "current_folder"),
	}
	if boolOption(opts, "directory") {
		req.Mode = "openFolder"
	}
	return req
}

func parseSaveOptions(opts map[string]dbus.Variant) Request {
	req := Request{
		Mode:          "save",
		Filters:       globs(opts),
		CurrentName:   stringOption(opts, "current_name"),
		CurrentFolder: pathOption(opts, "current_folder"),
	}
	if file := pathOption(opts, "current_file"); file != "" {
		req.CurrentFolder = filepath.Dir(file)
		if req.CurrentName == "" {
			req.CurrentName = filepath.Base(file)
		}
	}
	return req
}

// globs returns the glob patterns of the current filter, or of the first
// filter when the app names none. MIME types become globs of their known
// extensions.
// shortcut: the picker has no filter switcher, so only one filter applies; add a selector to FilePicker to offer them all.
func globs(opts map[string]dbus.Variant) []string {
	var chosen filter
	if v, ok := opts["current_filter"]; !ok || v.Store(&chosen) != nil {
		var all []filter
		if v, ok := opts["filters"]; !ok || v.Store(&all) != nil || len(all) == 0 {
			return nil
		}
		chosen = all[0]
	}
	var out []string
	for _, p := range chosen.Patterns {
		switch p.Kind {
		case 0:
			out = append(out, p.Pattern)
		case 1:
			exts, _ := mime.ExtensionsByType(p.Pattern)
			if len(exts) == 0 {
				// A MIME type we cannot map (e.g. image/*): show everything rather than nothing.
				return nil
			}
			for _, ext := range exts {
				out = append(out, "*"+ext)
			}
		}
	}
	return out
}

func boolOption(opts map[string]dbus.Variant, key string) bool {
	b, _ := opts[key].Value().(bool)
	return b
}

func stringOption(opts map[string]dbus.Variant, key string) string {
	s, _ := opts[key].Value().(string)
	return s
}

// pathOption reads a portal "ay" path, which is NUL-terminated.
func pathOption(opts map[string]dbus.Variant, key string) string {
	b, _ := opts[key].Value().([]byte)
	return strings.TrimRight(string(b), "\x00")
}
