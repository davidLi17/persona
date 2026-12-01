package assistantwire

import (
	"slices"
	"testing"
)

func TestNotificationRoutesRegistered(t *testing.T) {
	for _, want := range []string{
		"GET /api/v1/assistant/notifications",
		"POST /api/v1/assistant/notifications/{id}/ack",
	} {
		if !slices.Contains(Routes, want) {
			t.Errorf("assistantwire.Routes missing %q", want)
		}
	}
}

func TestNotificationKindValid(t *testing.T) {
	if !NotificationKindNotifyUser.Valid() || !NotificationKindRoutinePush.Valid() {
		t.Fatal("known notification kinds must be valid")
	}
	if NotificationKind("future_kind").Valid() {
		t.Fatal("unknown notification kind must not be valid")
	}
}
