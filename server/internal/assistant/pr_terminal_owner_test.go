package assistant

import "testing"

func TestTerminalPRDoesNotRouteToAgent(t *testing.T) {
	for _, state := range []string{"merged", "closed"} {
		t.Run(state, func(t *testing.T) {
			task := Todo{ID: "task"}
			held := &TaskReview{WaitingOn: parkSomeoneElse, Evidence: &ParkEvidence{Kind: "merge_review", URL: "https://github.com/example/app/pull/12", Ready: true}}
			status := TodoPRStatus{State: state, URL: held.Evidence.URL, HeadOID: "head"}
			if events := extractPREvents(task, todoStage{PR: status.URL}, held, status); len(events) != 0 {
				t.Fatalf("terminal event routed to Agent: %+v", events)
			}
		})
	}
}
