package assistantwire

import (
	"time"

	"github.com/nwverse/persona/server/internal/wireids"
)

// notificationRoutes are the assistant's unified notification log routes: full-access clients
// read durable notify_user and scheduled-task push records and mark them handled or unhandled.
var notificationRoutes = []string{
	"GET /api/v1/assistant/notifications",
	"POST /api/v1/assistant/notifications/{id}/ack",
}

func init() { Routes = append(Routes, notificationRoutes...) }

// EventNotificationsChanged is broadcast over ws.broadcast whenever a notification is recorded or acknowledged.
const EventNotificationsChanged = "assistant_notifications"

// NotificationID identifies one notification record in the unified assistant notification log.
type NotificationID string

// ScheduledTaskID identifies a scheduled routine or one-off task.
type ScheduledTaskID string

// ScheduleRunID identifies one recorded execution of a scheduled task.
type ScheduleRunID string

// NotificationKind classifies a persisted assistant notification record. Unknown values from newer peers keep
// their raw string and report Valid() == false.
type NotificationKind string

const (
	NotificationKindNotifyUser  NotificationKind = "notify_user"
	NotificationKindRoutinePush NotificationKind = "routine_push"
)

// Valid reports whether k is a known notification kind.
func (k NotificationKind) Valid() bool {
	switch k {
	case NotificationKindNotifyUser, NotificationKindRoutinePush:
		return true
	default:
		return false
	}
}

// NotificationRecord is one persisted notify_user or scheduled-task push record returned by
// GET /api/v1/assistant/notifications.
type NotificationRecord struct {
	ID                NotificationID    `json:"id"`
	Kind              NotificationKind  `json:"kind"`
	Source            string            `json:"source,omitempty"`
	Title             string            `json:"title"`
	Body              string            `json:"body,omitempty"`
	At                time.Time         `json:"at"`
	MachineID         wireids.MachineID `json:"machine_id,omitempty"`
	SessionID         wireids.SessionID `json:"session_id,omitempty"`
	ConversationTitle string            `json:"conversation_title,omitempty"`
	TodoID            wireids.TodoID    `json:"todo_id,omitempty"`
	TaskID            ScheduledTaskID   `json:"task_id,omitempty"`
	TaskTitle         string            `json:"task_title,omitempty"`
	RunID             ScheduleRunID     `json:"run_id,omitempty"`
	RunStatus         string            `json:"run_status,omitempty"`
	Space             string            `json:"space,omitempty"`
	Held              bool              `json:"held,omitempty"`
	HeldReason        string            `json:"held_reason,omitempty"`
	AckedAt           *time.Time        `json:"acked_at,omitempty"`
}

// NotificationsResponse answers GET /api/v1/assistant/notifications, newest first.
type NotificationsResponse struct {
	Notifications []NotificationRecord `json:"notifications"`
}

// NotificationAckRequest is the optional body of POST /api/v1/assistant/notifications/{id}/ack.
// Omitting Handled defaults to true.
type NotificationAckRequest struct {
	Handled *bool `json:"handled,omitempty"`
}

// NotificationAckResponse answers POST /api/v1/assistant/notifications/{id}/ack.
type NotificationAckResponse struct {
	Notification NotificationRecord `json:"notification"`
}
