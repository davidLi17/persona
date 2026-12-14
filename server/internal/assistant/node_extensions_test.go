package assistant

import (
	"reflect"
	"testing"

	"github.com/nwverse/persona/server/internal/devices"
)

func TestExtensionNodeCallbacksPreserveConnectedAndResumed(t *testing.T) {
	for _, event := range []string{"connected", "resumed"} {
		t.Run(event, func(t *testing.T) {
			var got []string
			opts := extensionNodeCallbacks(devices.Options{
				OnConnected: func(machine string) { got = append(got, "connected:"+machine) },
				OnResumed:   func(machine string) { got = append(got, "resumed:"+machine) },
			}, func(machine string) { got = append(got, "extension:"+machine) })
			callback := opts.OnConnected
			if event == "resumed" {
				callback = opts.OnResumed
			}
			callback("node")
			want := []string{"extension:node", event + ":node"}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("callbacks = %v, want %v", got, want)
			}
		})
	}
}

func TestExtensionNodeCallbacksAllowMissingOriginal(t *testing.T) {
	var got []string
	opts := extensionNodeCallbacks(devices.Options{}, func(machine string) { got = append(got, machine) })
	if opts.OnConnected == nil || opts.OnResumed == nil {
		t.Fatal("both connection events must notify extensions without an original callback")
	}
	opts.OnConnected("node")
	opts.OnResumed("node")
	if !reflect.DeepEqual(got, []string{"node", "node"}) {
		t.Fatalf("notifications = %v, want one per event", got)
	}
}
