package filechooser

import "testing"

// The shell re-dials its subscription when it opens the picker; a pending
// request must survive that, or the app sees a cancel and the pick is lost.
func TestUnsubscribeKeepsPendingDuringResubscribe(t *testing.T) {
	m := &Manager{}
	ch := make(chan result, 1)
	m.pending.Store("1", pendingRequest{ch: ch})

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

// A request that arrives while the shell is re-dialing reaches it once it
// subscribes again.
func TestSubscribeReplaysPending(t *testing.T) {
	m := &Manager{}
	m.pending.Store("7", pendingRequest{req: Request{ID: "7"}, ch: make(chan result, 1)})

	select {
	case req := <-m.Subscribe("shell"):
		if req.ID != "7" {
			t.Fatalf("replayed %q, want 7", req.ID)
		}
	default:
		t.Fatal("pending request not replayed")
	}
}
