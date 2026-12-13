package overviewdigest

import (
	"context"

	"github.com/nwverse/persona/server/internal/assistantwire"
)

// CardPort is the constructor-built read-only port promoted through the root's
// thin Lark/briefing adapters. It carries no writes and adds no root methods.
type CardPort struct {
	source   Source
	settings func(context.Context) bool
}

// NewCardPort binds the server digest source and current manager settings reader.
func NewCardPort(source Source, settings func(context.Context) bool) CardPort {
	return CardPort{source: source, settings: settings}
}

// OverviewDigest reads the server-owned ranked projection.
func (p CardPort) OverviewDigest(ctx context.Context, axis string, limit int) (assistantwire.OverviewDigest, error) {
	return Read(ctx, p.source, axis, limit)
}

// FeishuCardChartsEnabled reads the current assistant profile on each render.
func (p CardPort) FeishuCardChartsEnabled(ctx context.Context) bool {
	return p.settings == nil || p.settings(ctx)
}
