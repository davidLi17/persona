package assistantwire

import "time"

// TodoJourney contains the canonical next action and milestone candidates for a linked topic.
type TodoJourney struct {
	Events     []TodoJourneyEvent
	NextAction TodoJourneyNextAction
}

type TodoJourneyEventCategory string

const (
	TodoJourneyCategoryLifecycle   TodoJourneyEventCategory = "lifecycle"
	TodoJourneyCategoryQueue       TodoJourneyEventCategory = "queue"
	TodoJourneyCategoryBlocker     TodoJourneyEventCategory = "blocker"
	TodoJourneyCategoryRecovery    TodoJourneyEventCategory = "recovery"
	TodoJourneyCategorySupervision TodoJourneyEventCategory = "supervision"
	TodoJourneyCategoryPR          TodoJourneyEventCategory = "pr"
	TodoJourneyCategoryRun         TodoJourneyEventCategory = "run"
)

type TodoJourneyEventCode string

const (
	TodoJourneyEventCreated            TodoJourneyEventCode = "created"
	TodoJourneyEventReopened           TodoJourneyEventCode = "reopened"
	TodoJourneyEventSeen               TodoJourneyEventCode = "seen"
	TodoJourneyEventStartError         TodoJourneyEventCode = "start_error"
	TodoJourneyEventCancelled          TodoJourneyEventCode = "cancelled"
	TodoJourneyEventCompleted          TodoJourneyEventCode = "completed"
	TodoJourneyEventQueued             TodoJourneyEventCode = "queued"
	TodoJourneyEventQueuedBlocker      TodoJourneyEventCode = "queued_blocker"
	TodoJourneyEventQueuedPlacement    TodoJourneyEventCode = "queued_placement"
	TodoJourneyEventQueuedWorkspace    TodoJourneyEventCode = "queued_workspace"
	TodoJourneyEventQueuedRequestGate  TodoJourneyEventCode = "queued_request_gate"
	TodoJourneyEventBlockerAdded       TodoJourneyEventCode = "blocker_added"
	TodoJourneyEventBlockerResolved    TodoJourneyEventCode = "blocker_resolved"
	TodoJourneyEventBlockerCancelled   TodoJourneyEventCode = "blocker_cancelled"
	TodoJourneyEventRecoveryCheckpoint TodoJourneyEventCode = "recovery_checkpoint"
	TodoJourneyEventRecoveryAttempted  TodoJourneyEventCode = "recovery_attempted"
	TodoJourneyEventReview             TodoJourneyEventCode = "review"
	TodoJourneyEventReviewAccepted     TodoJourneyEventCode = "review_accepted"
	TodoJourneyEventReviewRework       TodoJourneyEventCode = "review_rework"
	TodoJourneyEventParked             TodoJourneyEventCode = "parked"
	TodoJourneyEventNeedsUser          TodoJourneyEventCode = "needs_user"
	TodoJourneyEventDecisionRecorded   TodoJourneyEventCode = "decision_recorded"
	TodoJourneyEventPRObserved         TodoJourneyEventCode = "pr_observed"
	TodoJourneyEventPRMerged           TodoJourneyEventCode = "pr_merged"
	TodoJourneyEventPRConflict         TodoJourneyEventCode = "pr_conflict"
	TodoJourneyEventLifecycleObserved  TodoJourneyEventCode = "lifecycle_observed"
	TodoJourneyEventRunStarted         TodoJourneyEventCode = "run_started"
	TodoJourneyEventRunFailed          TodoJourneyEventCode = "run_failed"
	TodoJourneyEventRunFinished        TodoJourneyEventCode = "run_finished"
)

// TodoJourneyEventParams is a closed, typed parameter set. Empty fields are omitted; no pre-rendered human summary crosses the wire.
type TodoJourneyEventParams struct {
	Error             TodoJourneyError          `json:"error,omitempty"`
	Reason            string                    `json:"reason,omitempty"`
	DoneBy            string                    `json:"done_by,omitempty"`
	DoneReason        string                    `json:"done_reason,omitempty"`
	QueueKey          string                    `json:"queue_key,omitempty"`
	QueueReason       string                    `json:"queue_reason,omitempty"`
	Attempts          int                       `json:"attempts,omitempty"`
	BlockerKind       TodoJourneyBlockerKind    `json:"blocker_kind,omitempty"`
	TargetRef         string                    `json:"target_ref,omitempty"`
	MachineID         TodoJourneyID             `json:"machine_id,omitempty"`
	SessionID         TodoJourneyID             `json:"session_id,omitempty"`
	BootEpoch         string                    `json:"boot_epoch,omitempty"`
	Round             int                       `json:"round,omitempty"`
	Verdict           string                    `json:"verdict,omitempty"`
	Note              string                    `json:"note,omitempty"`
	WaitingOn         string                    `json:"waiting_on,omitempty"`
	Source            string                    `json:"source,omitempty"`
	Question          string                    `json:"question,omitempty"`
	Choice            string                    `json:"choice,omitempty"`
	PRTitle           string                    `json:"pr_title,omitempty"`
	PRState           TodoJourneyPRState        `json:"pr_state,omitempty"`
	Checks            string                    `json:"checks,omitempty"`
	Review            string                    `json:"review,omitempty"`
	UserCheck         bool                      `json:"user_check,omitempty"`
	LifecycleState    TodoJourneyLifecycleState `json:"lifecycle_state,omitempty"`
	ReviewCount       int                       `json:"review_count,omitempty"`
	ReviewIntervalSec int                       `json:"review_interval_sec,omitempty"`
}

type TodoJourneyEvent struct {
	ID       TodoJourneyEventID       `json:"id"`
	At       time.Time                `json:"at"`
	Category TodoJourneyEventCategory `json:"category"`
	Code     TodoJourneyEventCode     `json:"code"`
	Params   TodoJourneyEventParams   `json:"params"`
	Ref      string                   `json:"ref,omitempty"`
	URL      string                   `json:"url,omitempty"`
	DeepLink string                   `json:"deep_link,omitempty"`
}

type TodoJourneyRunCounts struct {
	Total      int `json:"total"`
	Active     int `json:"active"`
	Unreleased int `json:"unreleased,omitempty"`
	Succeeded  int `json:"succeeded"`
	Failed     int `json:"failed"`
}

type TodoJourneyAction string

const (
	TodoJourneyActionRecipientInvalid TodoJourneyAction = "recipient_invalid"
	TodoJourneyActionExpired          TodoJourneyAction = "expired"
	TodoJourneyActionVerifyWork       TodoJourneyAction = "verify_work"
	TodoJourneyActionAnswerDecision   TodoJourneyAction = "answer_decision"
	TodoJourneyActionUnblock          TodoJourneyAction = "unblock"
	TodoJourneyActionRecheckStale     TodoJourneyAction = "recheck_stale"
	TodoJourneyActionReviewWait       TodoJourneyAction = "review_wait"
	TodoJourneyActionMonitorRunning   TodoJourneyAction = "monitor_running"
	TodoJourneyActionStartOrPlan      TodoJourneyAction = "start_or_plan"
	TodoJourneyActionClosed           TodoJourneyAction = "closed"
)

type TodoJourneyReason string

const (
	TodoJourneyReasonRecipientInvalid TodoJourneyReason = "lifecycle_recipient_invalid"
	TodoJourneyReasonExpired          TodoJourneyReason = "lifecycle_expired"
	TodoJourneyReasonUserCheck        TodoJourneyReason = "accepted_user_check"
	TodoJourneyReasonDecision         TodoJourneyReason = "owner_decision_pending"
	TodoJourneyReasonBlocker          TodoJourneyReason = "active_blocker"
	TodoJourneyReasonNeedsRecheck     TodoJourneyReason = "lifecycle_needs_recheck"
	TodoJourneyReasonParked           TodoJourneyReason = "supervision_parked"
	TodoJourneyReasonWaiting          TodoJourneyReason = "task_waiting"
	TodoJourneyReasonRunning          TodoJourneyReason = "agent_running"
	TodoJourneyReasonStartFailed      TodoJourneyReason = "start_failed"
	TodoJourneyReasonQueued           TodoJourneyReason = "execution_queued"
	TodoJourneyReasonOpenIdle         TodoJourneyReason = "open_without_active_run"
	TodoJourneyReasonCancelled        TodoJourneyReason = "cancelled"
	TodoJourneyReasonCompleted        TodoJourneyReason = "completed"
)

type TodoJourneyTarget string

const (
	TodoJourneyTargetNone         TodoJourneyTarget = ""
	TodoJourneyTargetVerification TodoJourneyTarget = "verification"
	TodoJourneyTargetDecision     TodoJourneyTarget = "decision"
	TodoJourneyTargetBlockers     TodoJourneyTarget = "blockers"
	TodoJourneyTargetWait         TodoJourneyTarget = "wait"
	TodoJourneyTargetAgents       TodoJourneyTarget = "agents"
	TodoJourneyTargetPlan         TodoJourneyTarget = "plan"
)

// TodoJourneyWaitDetails carries the recorded reason and wake clock for review_wait; clients render no raw wait kind.
type TodoJourneyWaitDetails struct {
	Reason string    `json:"reason,omitempty"`
	Target string    `json:"target,omitempty"`
	WakeAt time.Time `json:"wake_at,omitzero"`
	Until  time.Time `json:"until,omitzero"`
}

type TodoJourneyNextAction struct {
	Action     TodoJourneyAction       `json:"action"`
	Reason     TodoJourneyReason       `json:"reason"`
	Target     TodoJourneyTarget       `json:"target,omitempty"`
	Since      time.Time               `json:"since,omitzero"`
	AgeSeconds int64                   `json:"age_seconds"`
	Ref        string                  `json:"ref,omitempty"`
	Wait       *TodoJourneyWaitDetails `json:"wait,omitempty"`
}
