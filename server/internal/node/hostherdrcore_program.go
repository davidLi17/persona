package node

import (
	"context"

	"github.com/nwverse/persona/server/internal/herdrcore"
)

// A prepared start exists only on Windows Herdr App launches. It is carried through
// creation, so terminal.run starts the program before any screen or readiness checks.
type herdrCoreProgramKey struct{}

func herdrCoreProgramIn(ctx context.Context) *herdrcore.RunOpts {
	p, _ := ctx.Value(herdrCoreProgramKey{}).(*herdrcore.RunOpts)
	return p
}
