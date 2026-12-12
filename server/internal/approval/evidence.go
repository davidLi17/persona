package approval

import (
	"errors"
	"strings"

	"github.com/nwverse/persona/server/internal/botcard"
	"github.com/nwverse/persona/server/internal/proto"
)

// ValidateContext accepts only a short explanation and a safe, user-opened link.
// The evidence is private card metadata, never part of the outgoing message.
func ValidateContext(view *proto.QuestionContext) error {
	if view == nil {
		return nil
	}
	if strings.TrimSpace(view.Fallback) == "" || len([]rune(view.Fallback)) > 2000 {
		return errors.New("context_view.fallback requires 1 to 2000 characters")
	}
	if view.PreviewURL != "" {
		u, ok := botcard.NormalizeVisualURL(view.PreviewURL)
		if !ok {
			return errors.New("context_view.preview_url must be an http(s) link")
		}
		view.PreviewURL = u
	}
	return nil
}
