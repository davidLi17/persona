package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

const ownerDeferredKey = "assistant.owner_pending.v1"

// Only the serial consumer touches recent and the retry journal. A send
// registers its place, never waits for a model, and never holds a row lock
// during inference. Reads always use the last committed decision.
type ownerMemoryQueue struct {
	mu     sync.Mutex
	tail   chan struct{}
	recent [128][2]string
	next   int
}

// Only transiently failed inputs need a durable copy, never a model answer,
// inferred permission, Wiki catalog or snapshot of old decisions.
type deferredOwnerInput struct {
	Machine string
	Input   OwnerDecision
}

func (s *Service) queueOwnerInput(ctx context.Context, machine string, d OwnerDecision) {
	s.scheduleOwnerInputs(context.WithoutCancel(ctx), &deferredOwnerInput{Machine: machine, Input: d})
}

// Called by the existing five-minute memory tick, including after a restart.
func (s *Service) retryOwnerInputs(ctx context.Context) {
	if s.stopping.Load() || ctx.Err() != nil || s.hello(ctx).Assistant.Standby {
		return
	}
	s.scheduleOwnerInputs(ctx, nil)
}

func (s *Service) scheduleOwnerInputs(ctx context.Context, in *deferredOwnerInput) {
	q := &s.ownerMemory
	done := make(chan struct{})
	q.mu.Lock()
	previous := q.tail
	q.tail = done
	q.mu.Unlock()
	s.goWorkerOutcome(func() {
		if previous != nil {
			<-previous
		}
		saved, err := s.processOwnerInputs(ctx, in)
		if err != nil {
			s.logf("owner memory: deferred input storage unavailable")
		}
		q.mu.Lock()
		if q.tail == done {
			q.tail = nil
		}
		close(done)
		q.mu.Unlock()
		if syncOwnerWiki == nil || len(saved) == 0 {
			return
		}
		wiki, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		for _, v := range saved {
			syncOwnerWiki(wiki, s, v)
		}
	})
}

func (s *Service) processOwnerInputs(ctx context.Context, in *deferredOwnerInput) ([]OwnerDecision, error) {
	st := s.store()
	if st == nil {
		return nil, errors.New("no owner memory store")
	}
	var sealed string
	if _, err := st.Setting(ctx, ownerDeferredKey, &sealed); err != nil {
		return nil, err
	}
	var pending []deferredOwnerInput
	if sealed != "" {
		plain, err := s.models.secret.Open(sealed)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(plain), &pending); err != nil {
			return nil, err
		}
	}
	if in != nil {
		for _, p := range pending {
			if p.Machine == in.Machine && ownerSendRecorded([]OwnerDecision{p.Input}, in.Input) {
				in = nil
				break
			}
		}
		if in != nil {
			pending = append(pending, *in)
		}
	}
	if len(pending) == 0 {
		return nil, nil
	}
	// Limit a recovery pass. Preserve the order of corrections, re-reading
	// the live scope and committed history for each one, even on a retry.
	var saved []OwnerDecision
	for range min(len(pending), 8) {
		p := pending[0]
		if time.Since(p.Input.At) > 7*24*time.Hour || !safeOwnerInput(p.Input.Quote) {
			pending = pending[1:]
			continue
		}
		result, err := s.judgeOwnerInput(ctx, p.Machine, p.Input)
		if err != nil {
			if errors.Is(err, errPurposeCircuitOpen) {
				s.logf("owner memory: kb circuit open, judgment deferred")
			} else {
				s.logf("owner memory: judgment deferred")
			}
			break
		}
		saved = append(saved, result...)
		pending = pending[1:]
	}
	if len(pending) == 0 && sealed == "" {
		return saved, nil
	}
	next := ""
	if len(pending) > 0 {
		// Bound temporary storage during prolonged outages.
		if len(pending) > 256 {
			pending = pending[len(pending)-256:]
			s.logf("owner memory: deferred input limit reached, oldest expired")
		}
		raw, err := json.Marshal(pending)
		if err != nil {
			return saved, err
		}
		next, err = s.models.secret.Seal(string(raw))
		if err != nil {
			return saved, err
		}
	}
	bound, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return saved, st.PutSetting(bound, ownerDeferredKey, next)
}
