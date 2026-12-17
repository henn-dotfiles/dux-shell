package filechooser

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"testing"

	"github.com/godbus/dbus/v5"
)

type wirePattern struct {
	Kind    uint32
	Pattern string
}

type wireFilter struct {
	Name     string
	Patterns []wirePattern
}

// wire encodes opts as a D-Bus message body and decodes it again, so the
// variants hold the generic values godbus produces for real portal calls.
func wire(t *testing.T, opts map[string]dbus.Variant) map[string]dbus.Variant {
	t.Helper()
	msg := &dbus.Message{
		Type:    dbus.TypeSignal,
		Headers: map[dbus.HeaderField]dbus.Variant{dbus.FieldPath: dbus.MakeVariant(dbus.ObjectPath("/t")), dbus.FieldInterface: dbus.MakeVariant("t.T"), dbus.FieldMember: dbus.MakeVariant("T"), dbus.FieldSignature: dbus.MakeVariant(dbus.SignatureOf(opts))},
		Body:    []any{opts},
	}
	var buf bytes.Buffer
	if err := msg.EncodeTo(&buf, binary.LittleEndian); err != nil {
		t.Fatal(err)
	}
	decoded, err := dbus.DecodeMessage(&buf)
	if err != nil {
		t.Fatal(err)
	}
	return decoded.Body[0].(map[string]dbus.Variant)
}

func TestParseOpenOptions(t *testing.T) {
	filters := []wireFilter{
		{"Images", []wirePattern{{0, "*.PNG"}, {1, "image/jpeg"}}},
		{"All", []wirePattern{{0, "*"}}},
	}
	req := parseOpenOptions(wire(t, map[string]dbus.Variant{
		"multiple":       dbus.MakeVariant(true),
		"filters":        dbus.MakeVariant(filters),
		"current_folder": dbus.MakeVariant([]byte("/home/u/Pictures\x00")),
	}))
	if req.Mode != "open" || !req.Multiple || req.CurrentFolder != "/home/u/Pictures" {
		t.Fatalf("unexpected request: %+v", req)
	}
	if len(req.Filters) < 2 || req.Filters[0] != "*.PNG" {
		t.Fatalf("filters = %v, want *.PNG plus jpeg globs", req.Filters)
	}

	req = parseOpenOptions(wire(t, map[string]dbus.Variant{
		"directory":      dbus.MakeVariant(true),
		"filters":        dbus.MakeVariant(filters),
		"current_filter": dbus.MakeVariant(filters[1]),
	}))
	if req.Mode != "openFolder" || !reflect.DeepEqual(req.Filters, []string{"*"}) {
		t.Fatalf("unexpected request: %+v", req)
	}
}

func TestParseSaveOptions(t *testing.T) {
	req := parseSaveOptions(wire(t, map[string]dbus.Variant{
		"current_file": dbus.MakeVariant([]byte("/tmp/doc/report.pdf\x00")),
	}))
	if req.Mode != "save" || req.CurrentFolder != "/tmp/doc" || req.CurrentName != "report.pdf" {
		t.Fatalf("unexpected request: %+v", req)
	}

	req = parseSaveOptions(wire(t, map[string]dbus.Variant{
		"current_name": dbus.MakeVariant("new.txt"),
		"filters":      dbus.MakeVariant([]wireFilter{{"Any image", []wirePattern{{1, "image/*"}}}}),
	}))
	if req.CurrentName != "new.txt" || req.Filters != nil {
		t.Fatalf("unexpected request: %+v", req)
	}
}

func TestRespondSettlesOnce(t *testing.T) {
	m := &Manager{}
	ch := make(chan result, 1)
	m.pending.Store("1", pendingRequest{ch: ch})
	if !m.Respond("1", []string{"/a b"}, true) {
		t.Fatal("first Respond failed")
	}
	if m.Respond("1", nil, false) {
		t.Fatal("second Respond succeeded")
	}
	if res := <-ch; !res.accepted || res.paths[0] != "/a b" {
		t.Fatalf("result = %+v", res)
	}
}
