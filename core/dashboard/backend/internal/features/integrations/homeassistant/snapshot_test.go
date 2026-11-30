package homeassistant

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"alfheim/dashboard/internal/features/plugins"
)

// TestMemberHandler_Snapshot covers the kiosk read (#964): an enabled plugin
// returns its status and pinned states, a household without the plugin gets
// a zero status and no Home Assistant call.
func TestMemberHandler_Snapshot(t *testing.T) {
	d := newHADouble(t)
	inst := instance(hhA, d.srv.URL, `{"allow_control":true}`)
	access := &fakeAccess{inst: map[uuid.UUID]plugins.Instance{hhA: inst}}
	log, _ := bufLog()
	h := NewMemberHandler(access, NewStates(access, testClient()), log)

	status, states, err := h.Snapshot(context.Background(), hhA)
	if err != nil || !status.Enabled || !status.AllowControl || states == nil {
		t.Fatalf("household A: status %+v, states %v, err %v", status, states, err)
	}
	status, states, err = h.Snapshot(context.Background(), hhB)
	if err != nil || status.Enabled || states != nil {
		t.Fatalf("household B has no plugin: status %+v, states %v, err %v", status, states, err)
	}
}
