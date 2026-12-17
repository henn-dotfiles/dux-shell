package filechooser

import "testing"

// The shell re-dials its subscription when it opens the picker; a pending
// request must survive that, or the app sees a cancel and the pick is lost.
func TestUnsubscribeKeepsPendingDuringResubscribe(t *testing.T) {
	m := &Manager{}
	ch := make(chan result, 1)
	m.pending.Store("1", ch)

	m.Subscribe("old")
	m.Unsubscribe("old")
	m.Subscribe("new")

	select {
	case <-ch:
		t.Fatal("pending request cancelled on resubscribe")
	default:
	}
	if !m.Respond("1", []string{"/tmp/a"}, true) {
		t.Fatal("pending request lost")
	}
}
