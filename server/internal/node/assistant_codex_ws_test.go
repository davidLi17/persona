package node

import (
	"encoding/json"
	"io"
	"testing"
)

func TestAssistantCodexWSActiveTurn(t *testing.T) {
	n := codexTestNode(t)
	withFakeHub(t, n)
	p, c, f := newFakeCodex(t, n, t.TempDir())
	p.id, c.threadID = testThread, testThread
	n.procs[p.id] = p
	f.results["turn/start"] = map[string]any{"turn": map[string]string{"id": "first"}}
	f.results["thread/backgroundTerminals/list"] = map[string]any{"data": []string{}}
	const warning = "Falling back from WebSockets to HTTPS transport. Connection reset"
	event := func(method string, params map[string]any) {
		data, _ := json.Marshal(params)
		c.receive(codexMessage{Method: method, Params: data})
	}
	warn := func(thread, turn, message string) {
		event("warning", map[string]any{"threadId": thread, "turnId": turn, "message": message})
	}
	warn(testThread, "", warning)
	if err := c.deliver(t.Context(), "", warning, nil); err != nil {
		t.Fatal(err)
	}
	warn("other", "", "Falling back from WebSockets to HTTPS transport.")
	warn(testThread, "other", warning)
	warn(testThread, "", "prewarm timeout")
	warn("", "", warning)
	event("item/completed", map[string]any{"threadId": testThread, "item": map[string]string{"type": "commandExecution", "text": warning}})
	c.mu.Lock()
	before := c.ws
	c.mu.Unlock()
	if before.warned || before.restart {
		t.Fatal("unrelated event marked the turn")
	}
	warn(testThread, "", warning)
	if err := c.deliver(t.Context(), "", "follow up", nil); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	running := c.ws
	c.mu.Unlock()
	if !running.warned || running.restart || running.started != before.started || len(f.sent("turn/steer")) != 1 || len(f.sent("turn/start")) != 1 || p.stopped.Load() {
		t.Fatal("warning disrupted the running turn")
	}
	event("turn/completed", map[string]any{"threadId": testThread, "turn": map[string]string{"id": "first", "status": "completed"}})
	c.mu.Lock()
	pending := c.ws.restart
	c.mu.Unlock()
	if !pending || p.stopped.Load() || len(f.sent("turn/interrupt")) != 0 {
		t.Fatal("must wait for independent input")
	}
}

func TestAssistantCodexWSDefersForWork(t *testing.T) {
	for _, work := range []string{"turn", "approval", "compaction", "background", "unknown inventory"} {
		t.Run(work, func(t *testing.T) {
			n := codexTestNode(t)
			p, c, f := newFakeCodex(t, n, t.TempDir())
			p.id, c.threadID = testThread, testThread
			n.procs[p.id] = p
			c.ws.restart = true
			p.tasksObserved = true
			switch work {
			case "turn":
				c.turnID = "busy"
			case "approval":
				c.asks["ask"] = func() {}
			case "compaction":
				p.compacting = true
			case "background":
				p.tasks = []string{"running"}
				f.results["thread/backgroundTerminals/list"] = map[string]any{"data": []map[string]string{{"command": "running"}}}
			case "unknown inventory":
				p.tasksObserved = false
			}
			if n.reconnectAssistantCodex(t.Context(), p, p.model) != p || p.stopped.Load() || !c.ws.restart || len(f.sent("thread/backgroundTerminals/clean")) != 0 {
				t.Fatal("lost work or retry")
			}
		})
	}
}

func TestAssistantCodexWSLostSteerReply(t *testing.T) {
	n := codexTestNode(t)
	p, c, _ := newFakeCodex(t, n, t.TempDir())
	p.id, c.threadID, c.turnID = testThread, testThread, "running"
	var sent []string
	c.writeMessage = func(frame []byte) error {
		var m codexMessage
		if err := json.Unmarshal(frame, &m); err != nil {
			return err
		}
		sent = append(sent, m.Method)
		return io.ErrUnexpectedEOF
	}
	if err := c.deliver(t.Context(), "", "follow-up", nil); err == nil || len(sent) != 1 || sent[0] != "turn/steer" {
		t.Fatalf("ambiguous steer: methods %v, error %v", sent, err)
	}
}
