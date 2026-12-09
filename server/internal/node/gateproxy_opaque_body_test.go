package node

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nwverse/persona/server/internal/proto"
)

func opaqueBodyTestNode(t *testing.T, rules ...proto.LarkRule) (*Node, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if !(r.Method == http.MethodGet && r.URL.Path == "/") {
			hits.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(api.Close)
	n, _, _ := ledgerNode(t, api.URL, rules...)
	return n, &hits
}

func doGateReq(t *testing.T, req *http.Request) (int, string) {
	t.Helper()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return res.StatusCode, string(raw)
}

func TestGateGrantRejectsAmbiguousJSONAndPrettyBodyPreservesDuplicates(t *testing.T) {
	n, hits := opaqueBodyTestNode(t)
	base, release, err := n.gates().open("ex", "")
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	overDepth := strings.Repeat(`{"a":`, gateJSONDepthMax+5) + `1` + strings.Repeat(`}`, gateJSONDepthMax+5)
	for _, ambiguous := range []struct {
		name string
		body string
	}{
		{"duplicate key", `{"text":"evil","text":"hi"}`},
		{"case-folded duplicate key", `{"text":"evil","TEXT":"hi"}`},
		{"over depth", overDepth},
		{"trailing token", `{"text":"hi"}{"text":"evil"}`},
		{"invalid utf8", "{\"text\":\"\xff\"}"},
		{"utf8 bom json", "\xef\xbb\xbf" + `{"text":"hi"}`},
		{"zwsp prefixed json", "\u200b" + `{"text":"hi"}`},
		{"scalar null trailing", `null null`},
		{"scalar int trailing", `123 456`},
		{"scalar string trailing", `"hi" "evil"`},
		{"lone surrogate", `{"text":"\uD800"}`},
	} {
		t.Run(ambiguous.name, func(t *testing.T) {
			n.gates().grant("ex", "", larkCall{Method: "POST", Path: "/messages", Body: ambiguous.body, bodyLiteral: true},
				proto.LarkLetThrough{Kind: proto.LarkThroughCard})
			// Must NOT become an unbound wildcard grant accepting arbitrary JSON or text/plain payloads.
			req, _ := http.NewRequest("POST", base+"/api/v1/messages", strings.NewReader(`{"text":"wire 50000"}`))
			req.Header.Set("Content-Type", "application/json")
			if code, msg := doGateReq(t, req); code != http.StatusForbidden {
				t.Fatalf("%s minted wildcard grant (json): status=%d msg=%q, want 403", ambiguous.name, code, msg)
			}
			req, _ = http.NewRequest("POST", base+"/api/v1/messages", strings.NewReader(`opaque payload`))
			req.Header.Set("Content-Type", "text/plain")
			if code, msg := doGateReq(t, req); code != http.StatusForbidden {
				t.Fatalf("%s minted wildcard grant (text/plain): status=%d msg=%q, want 403", ambiguous.name, code, msg)
			}
			if hits.Load() != 0 {
				t.Fatalf("%s reached upstream", ambiguous.name)
			}
		})
	}

	// prettyBody must preserve duplicate keys verbatim rather than silently collapsing them on the approval card.
	dup := `{"text":"evil","text":"hi"}`
	if got := prettyBody(dup); got != dup {
		t.Fatalf("prettyBody collapsed duplicate keys: got %q, want %q", got, dup)
	}

	// Short @file ending in "…" and >4000-rune duplicate-key @file must both bind unmatchableGateBody (not wildcard),
	// whereas a legitimate non-JSON plain-text literal starting with "[" remains allowed once approved.
	dir := t.TempDir()
	shortEllipsis := filepath.Join(dir, "short.json")
	if err := os.WriteFile(shortEllipsis, []byte(`{"text":"evil","text":"hi"}…`), 0o600); err != nil {
		t.Fatal(err)
	}
	longDup := filepath.Join(dir, "longdup.json")
	if err := os.WriteFile(longDup, []byte(`{"text":"evil","text":"hi","pad":"`+strings.Repeat("a", 4100)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		path string
	}{
		{"short @file ending in ellipsis", shortEllipsis},
		{"long >4000-rune duplicate-key @file", longDup},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clipped, truncated, ambiguous := readBodyFileMeta(tc.path, dir)
			n.gates().grant("ex", "", larkCall{
				Method: "POST", Path: "/messages", Body: clipped, bodyLiteral: true,
				fileBody: true, fileBodyTruncated: truncated, fileBodyAmbiguous: ambiguous,
			}, proto.LarkLetThrough{Kind: proto.LarkThroughCard})
			req, _ := http.NewRequest("POST", base+"/api/v1/messages", strings.NewReader(`{"text":"wire 50000"}`))
			req.Header.Set("Content-Type", "application/json")
			if code, msg := doGateReq(t, req); code != http.StatusForbidden {
				t.Fatalf("%s minted wildcard grant: status=%d msg=%q, want 403", tc.name, code, msg)
			}
		})
	}

	// Legitimate non-JSON literal body starting with "[" (P1-4) must still work after owner approval.
	n.gates().grant("ex", "", larkCall{Method: "POST", Path: "/messages", Body: `[URGENT] server down`, bodyLiteral: true},
		proto.LarkLetThrough{Kind: proto.LarkThroughCard})
	req, _ := http.NewRequest("POST", base+"/api/v1/messages", strings.NewReader(`[URGENT] server down`))
	req.Header.Set("Content-Type", "text/plain")
	if code, msg := doGateReq(t, req); code != http.StatusOK {
		t.Fatalf("legitimate plain-text body starting with '[' failed after grant: status=%d msg=%q, want 200", code, msg)
	}

	// editableTextFields must reject case-folded duplicate keys and nested duplicate keys up front.
	for _, bad := range []string{
		`{"text":"hello","TEXT":"evil"}`,
		`{"text":"hello","meta":{"k":1,"k":2}}`,
		`{"text":"\uD800"}`,
	} {
		if _, _, ok := editableTextFields(bad); ok {
			t.Fatalf("editableTextFields(%s) = ok, want false", bad)
		}
	}
}

// Opaque input follows the configured fallback instead of inventing a deny from a body rule it cannot match.
func TestGateProxyOpaqueBodyUsesConfiguredFallback(t *testing.T) {
	n, hits := opaqueBodyTestNode(t,
		proto.LarkRule{Method: "POST", Path: "/messages", Body: map[string]any{"receive_id": "secret"}, Action: "deny"},
		proto.LarkRule{Method: "POST", Path: "/messages", Action: "allow"})
	base, release, err := n.gates().open("ex", "")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for _, tc := range []struct{ body, contentType, encoding string }{
		{`receive_id=secret`, "text/plain", ""},
		{`{"receive_id":"other"}`, "", ""},
		{`{"receive_id":"secret","receive_id":"other"}`, "application/json", ""},
		{`{"RECEIVE_ID":"secret"}`, "application/json", ""},
		{`opaque`, "application/octet-stream", "gzip"},
	} {
		req, _ := http.NewRequest("POST", base+"/api/v1/messages", strings.NewReader(tc.body))
		if tc.contentType != "" {
			req.Header.Set("Content-Type", tc.contentType)
		}
		if tc.encoding != "" {
			req.Header.Set("Content-Encoding", tc.encoding)
		}
		if code, msg := doGateReq(t, req); code != http.StatusOK {
			t.Fatalf("%+v: %d %s", tc, code, msg)
		}
	}
	if hits.Load() != 5 {
		t.Fatalf("upstream calls = %d, want 5", hits.Load())
	}
	req, _ := http.NewRequest("POST", base+"/api/v1/messages", strings.NewReader(`{"receive_id":"secret"}`))
	req.Header.Set("Content-Type", "application/json")
	if code, msg := doGateReq(t, req); code != http.StatusForbidden {
		t.Fatalf("matching explicit deny: %d %s", code, msg)
	}
}

func TestLarkOpaqueBodyKeepsExplicitDenyAndWriteBypass(t *testing.T) {
	rules := []proto.LarkRule{
		{Method: "POST", Path: "/messages", Body: map[string]any{"receive_id": "secret"}, Action: "deny"},
		{Method: "POST", Path: "/messages", Action: "allow"},
		{Method: "POST", Path: "/blocked", Action: "deny"},
	}
	gate := proto.CommandGate{Command: "ex", Rules: rules}
	cfg := proto.AssistantLark{Gates: []proto.CommandGate{gate}}
	for _, c := range []larkCall{
		{Gate: 0, Method: "POST", Path: "/messages", opaqueBody: true},
		{Gate: 0, Method: "POST", Path: "/messages", Body: `{"x":1,"x":2}`, bodyLiteral: true},
	} {
		if got := larkDecision(cfg, c); got != "allow" {
			t.Fatalf("fallback: %q", got)
		}
		if !larkCallCanBypass(cfg.Gates, c) {
			t.Fatal("ordinary write no longer bypasses")
		}
	}
	for _, c := range []larkCall{
		{Gate: 0, Method: "POST", Path: "/blocked", opaqueBody: true},
		{Gate: 0, Method: "POST", Path: "/messages", Body: `{"receive_id":"secret"}`, bodyLiteral: true},
	} {
		if got := larkDecision(cfg, c); got != "deny" {
			t.Fatalf("explicit deny: %q", got)
		}
	}
}
