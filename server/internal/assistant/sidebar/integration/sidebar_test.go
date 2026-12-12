package integration_test

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/nwverse/persona/server/internal/assistant"
	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/proto"
)

type hub struct {
	assistant.Hub
	mu      sync.Mutex
	rows    []proto.Session
	devices []assistantwire.Device
}

func (*hub) Hello(context.Context) (assistant.Hello, error) {
	return assistant.Hello{Owner: "owner", Assistant: assistantwire.Placement{MachineID: "box"}}, nil
}
func (h *hub) DeviceCall(_ context.Context, p assistant.DeviceCall) (json.RawMessage, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch p.Method {
	case assistant.DeviceDevicesList:
		devs := h.devices
		if devs == nil {
			devs = []assistantwire.Device{{ID: "box", Home: "/home/me", Online: true, Reachable: true}}
		}
		return json.Marshal(map[string]any{"devices": devs})
	case assistant.DeviceSessionsList:
		return json.Marshal(map[string]any{"sessions": h.rows})
	}
	return json.RawMessage(`{}`), nil
}
func (*hub) Broadcast(context.Context, assistant.Broadcast) {}
func (*hub) Snapshot(context.Context, assistant.Snapshot) (assistant.SnapshotResult, error) {
	return assistant.SnapshotResult{}, nil
}
func (*hub) Tell(string, any) error { return nil }
func (*hub) AppCall(context.Context, assistant.AppCall) (json.RawMessage, error) {
	return json.RawMessage(`{}`), nil
}
