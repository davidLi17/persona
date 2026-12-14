package assistant

import "github.com/nwverse/persona/server/internal/devices"

// extensionNodeCallbacks keeps the service's connection callbacks alongside the extension manager's notification.
func extensionNodeCallbacks(opts devices.Options, notify func(string)) devices.Options {
	forward := func(next func(string)) func(string) {
		return func(machine string) {
			notify(machine)
			if next != nil {
				next(machine)
			}
		}
	}
	opts.OnConnected = forward(opts.OnConnected)
	opts.OnResumed = forward(opts.OnResumed)
	return opts
}
