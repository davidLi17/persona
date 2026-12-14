package assistant

import (
	"context"
	"encoding/json"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/proto"
)

// Only the four-turn history page lags. The newest-item read and session status
// continue to describe the synthetic run, as they can during a node reconnect.
func TestScheduledHistoryUnknownKeepsRunAndDraft(t *testing.T) {
	for _, mode := range []string{"unreadable", "missing", "stale", "lagging_current", "background_missing", "needs_user"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFakeHub().withMachine()
				s := New(Options{Hub: f, Logf: testLogf(t)})
				s.turnPoll, s.runRetry = time.Second, time.Minute
				task := Task{ID: "history-watch", Title: "Synthetic check", Prompt: "Check synthetic data",
					Repeat: repeatInterval, EveryMinutes: 30, Enabled: true, LastSessionID: "s1"}
				task.stateRunKey = s.openTaskStateDraft()
				setTasks(s, task)
				prompt := proto.Item{ID: "run", Role: "user", Kind: proto.KindText, Text: hubRunPrompt(task.stateRunKey, "")}
				end := proto.Item{ID: "end", Role: "assistant", Kind: turnDurationKind}
				f.setItems(prompt, proto.Item{ID: "answer", Role: "assistant", Kind: proto.KindText, Text: "Preparing result"}, end)
				if mode == "background_missing" {
					f.setItems(prompt,
						proto.Item{ID: "background", Kind: proto.KindToolResult, ToolUseID: "bg",
							Text: "Command running in background with ID: b1. Output is being written to: /tmp/b1.output"},
						proto.Item{ID: "answer", Role: "assistant", Kind: proto.KindText, Text: "Preparing result"}, end)
				}
				working := proto.Session{SessionID: "s1", MachineID: "server", Assistant: true,
					Status: proto.StatusWorking, State: proto.StateWorking}
				f.setSessions("server", working)
				lag, reads := true, 0
				f.answerNode(DeviceSessionItems, func(_ string, raw json.RawMessage) (any, error) {
					var p struct {
						Turns int `json:"turns"`
					}
					if err := json.Unmarshal(raw, &p); err != nil {
						return nil, err
					}
					items := f.items
					if p.Turns == taskStateTurns {
						reads++
						if lag {
							switch mode {
							case "unreadable":
								return nil, context.DeadlineExceeded
							case "missing":
								items = items[1:]
							case "background_missing":
								if reads > 1 {
									items = items[1:]
								}
							case "lagging_current":
								items = []proto.Item{prompt, {ID: "old-answer", Role: "assistant", Kind: proto.KindText, Text: "Older snapshot"}}
							case "stale":
								items = []proto.Item{
									{ID: "old-run", Role: "user", Kind: proto.KindText, Text: hubRunPrompt("old-key", "")},
									{ID: "old-answer", Role: "assistant", Kind: proto.KindText, Text: "Previous result"},
								}
							}
						}
					}
					return map[string]any{"items": items}, nil
				})
				run := ScheduleRun{RefID: task.ID, Status: runOK, Phase: assistantwire.ScheduleRunning, MachineID: "server", SessionID: "s1", At: time.Now()}
				run.ID = s.recordRun(run)
				s.noteRound("server", "s1", task.ID, "", time.Now())
				done := make(chan struct{})
				go func() { s.watchScheduledRun(run, task, Device{ID: "server"}); close(done) }()
				synctest.Wait()
				time.Sleep(2 * s.turnPoll)
				synctest.Wait()
				idle := working
				idle.Status, idle.State = proto.StatusDone, proto.StateIdle
				if mode == "needs_user" {
					idle.State = proto.StateNeedsYou
				}
				f.setSessions("server", idle)
				time.Sleep(6 * s.turnPoll)
				synctest.Wait()
				select {
				case <-done:
					t.Fatal("unknown history ended the run before its real result")
				default:
				}
				s.sched.mu.Lock()
				_, open := s.sched.stateDrafts[task.stateRunKey]
				s.sched.mu.Unlock()
				if !open {
					t.Fatal("unknown history discarded the state draft")
				}
				if _, ok := s.liveRound("server", "s1", time.Now()); !ok {
					t.Fatal("unknown history ended the live round")
				}
				f.mu.Lock()
				lag = false
				f.items[len(f.items)-2].Text = "Real result"
				if mode == "background_missing" {
					f.items = append(f.items[:len(f.items)-1], proto.Item{ID: "background-done", Kind: proto.KindNotice,
						Task: &proto.TaskNote{ToolUseID: "bg", Status: "completed"}}, end)
				}
				f.mu.Unlock()
				if _, err := s.toolScheduleStateSet(t.Context(), "server", "s1", mergedRunArgs(task.stateRunKey, "real cursor")); err != nil {
					t.Fatal(err)
				}
				idle.State = proto.StateIdle
				f.setSessions("server", idle)
				// Recover with the same newest item ID: history catching up must be
				// reread even if the separate newest-item endpoint has not changed.
				time.Sleep(5 * s.turnPoll)
				synctest.Wait()
				select {
				case <-done:
				default:
					t.Fatal("recovered history did not finish the run")
				}
				got, _ := taskByID(s, task.ID)
				if got.StateNote == nil || got.StateNote.Text != "real cursor" {
					t.Fatalf("lost real result: %+v", got.StateNote)
				}
				_, runs := scheduleState(s)
				if len(runs) != 1 || runs[0].Status != runOK || runs[0].Phase != assistantwire.ScheduleSucceeded || f.sent() != 0 {
					t.Fatalf("run replayed or failed: sends=%d runs=%+v", f.sent(), runs)
				}
				if reads < 2 {
					t.Fatalf("history was not retried: %d reads", reads)
				}
			})
		})
	}
}

func TestTaskStateHistorySettlementExits(t *testing.T) {
	for _, outcome := range []string{"normal", "needs_user", "interrupted", "superseded", "timeout"} {
		t.Run(outcome, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFakeHub().withMachine()
				s := New(Options{Hub: f, Logf: testLogf(t)})
				s.turnPoll = time.Second
				key := s.openTaskStateDraft()
				prompt := proto.Item{ID: "run", Role: "user", Kind: proto.KindText, Text: hubRunPrompt(key, "")}
				f.setItems(prompt, proto.Item{ID: "done", Role: "assistant", Kind: proto.KindText, Text: "Real result"})
				idle := proto.Session{SessionID: "s1", Assistant: true, Status: proto.StatusDone, State: proto.StateIdle}
				switch outcome {
				case "needs_user":
					idle.State = proto.StateNeedsYou
				case "interrupted":
					idle.Status = proto.StatusInterrupted
				case "superseded":
					f.setItems(proto.Item{ID: "next", Role: "user", Kind: proto.KindText, Text: hubRunPrompt("next-key", "")})
				case "timeout":
					f.setItems(proto.Item{ID: "unknown", Role: "assistant", Kind: proto.KindText, Text: "Page without a prompt"})
				}
				f.setSessions("server", idle)
				ctx, cancel := context.WithTimeout(t.Context(), runWatchTimeout)
				defer cancel()
				started := time.Now()
				items, _, ok := s.waitRunBackground(ctx, "server", "s1", key)
				if ok != (outcome == "normal") {
					t.Fatalf("settled=%v for %s", ok, outcome)
				}
				if ok && items[len(items)-1].Text != "Real result" {
					t.Fatal("lost the actual result")
				}
				if outcome == "timeout" && (ctx.Err() != context.DeadlineExceeded || time.Since(started) != runWatchTimeout) {
					t.Fatalf("unknown history bypassed the 30-minute limit: elapsed=%v err=%v", time.Since(started), ctx.Err())
				}
				if outcome != "timeout" && time.Since(started) > 3*s.turnPoll {
					t.Fatal("terminal result did not finish promptly")
				}
				if f.sent() != 0 {
					t.Fatal("settlement resent the task")
				}
			})
		})
	}
}

func TestScheduledHistoryWatchTimeoutDoesNotCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFakeHub().withMachine()
		s := New(Options{Hub: f, Logf: testLogf(t)})
		s.turnPoll = time.Second
		task := Task{ID: "timeout", Repeat: repeatInterval, LastSessionID: "s1"}
		task.stateRunKey = s.openTaskStateDraft()
		setTasks(s, task)
		f.setItems(proto.Item{ID: "run", Role: "user", Kind: proto.KindText, Text: hubRunPrompt(task.stateRunKey, "")},
			proto.Item{ID: "answer", Role: "assistant", Kind: proto.KindText, Text: "Preparing result"})
		f.answerNode(DeviceSessionItems, func(_ string, raw json.RawMessage) (any, error) {
			var p struct {
				Turns int `json:"turns"`
			}
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, err
			}
			if p.Turns == taskStateTurns {
				return nil, context.DeadlineExceeded
			}
			return map[string]any{"items": f.items}, nil
		})
		working := proto.Session{SessionID: "s1", Assistant: true, Status: proto.StatusWorking, State: proto.StateWorking}
		f.setSessions("server", working)
		run := ScheduleRun{RefID: task.ID, Status: runOK, MachineID: "server", SessionID: "s1", At: time.Now()}
		run.ID = s.recordRun(run)
		done := make(chan struct{})
		go func() { s.watchScheduledRun(run, task, Device{ID: "server"}); close(done) }()
		synctest.Wait()
		time.Sleep(2 * s.turnPoll)
		synctest.Wait()
		working.Status, working.State = proto.StatusDone, proto.StateIdle
		f.setSessions("server", working)
		time.Sleep(runWatchTimeout - 3*s.turnPoll)
		synctest.Wait()
		select {
		case <-done:
			t.Fatal("watch ended before the original total timeout")
		default:
		}
		time.Sleep(2 * s.turnPoll)
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("history reads extended the original total timeout")
		}
		_, runs := scheduleState(s)
		if len(runs) != 1 || runs[0].Status != runUnknown || runs[0].Phase != assistantwire.ScheduleUnconfirmed || f.sent() != 0 {
			t.Fatalf("timeout committed or resent the task: sends=%d runs=%+v", f.sent(), runs)
		}
		s.sched.mu.Lock()
		defer s.sched.mu.Unlock()
		if len(s.sched.stateDrafts) != 0 {
			t.Fatal("timeout leaked its state draft")
		}
	})
}

func TestScheduledTurnUnknownTailKeepsWatching(t *testing.T) {
	for _, mode := range []string{"unreadable", "mid_tool", "rebuilt_unreadable"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newFakeHub().withMachine()
				s := New(Options{Hub: f, Logf: testLogf(t)})
				s.turnPoll = time.Second
				working := proto.Session{SessionID: "s1", Status: proto.StatusWorking, State: proto.StateWorking}
				if mode == "rebuilt_unreadable" {
					working.Status, working.State = proto.StatusDone, proto.StateIdle
				}
				f.setSessions("server", working)
				f.setItems(proto.Item{ID: "tool", Role: "assistant", Kind: proto.KindToolUse, ToolUseID: "tool-1"})
				lag := mode != "mid_tool"
				f.answerNode(DeviceSessionItems, func(_ string, raw json.RawMessage) (any, error) {
					if lag {
						return nil, context.DeadlineExceeded
					}
					return map[string]any{"items": f.items}, nil
				})
				ctx, cancel := context.WithTimeout(t.Context(), runWatchTimeout)
				defer cancel()
				done := make(chan bool, 1)
				go func() {
					ended, _ := s.waitTurnEndTracked(ctx, "server", "s1", nil, mode == "rebuilt_unreadable", nil)
					done <- ended
				}()
				synctest.Wait()
				time.Sleep(2 * s.turnPoll)
				synctest.Wait()
				idle := working
				idle.Status, idle.State = proto.StatusDone, proto.StateIdle
				f.setSessions("server", idle)
				time.Sleep(4 * s.turnPoll)
				synctest.Wait()
				select {
				case <-done:
					t.Fatal("unreadable or active tool tail counted as idle")
				default:
				}
				f.mu.Lock()
				lag = false
				f.mu.Unlock()
				f.setItems(proto.Item{ID: "result", Role: "assistant", Kind: proto.KindText, Text: "Real result"})
				time.Sleep(3 * s.turnPoll)
				synctest.Wait()
				select {
				case ended := <-done:
					if !ended {
						t.Fatal("result not observed")
					}
				default:
					t.Fatal("real result did not finish the watcher")
				}
			})
		})
	}
}
