package extmgr

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/extension"
)

// The new tests run their real stdio extension directly on Windows, without a shell.
func localUIForWindows(t *testing.T, dir string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		return
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "bin", "ui.exe"), program, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, extension.ManifestFile)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err = json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["runtime"] = map[string]any{
		"command": map[string]string{runtime.GOOS + "-" + runtime.GOARCH: "bin/ui.exe"},
		"env":     map[string]string{"EXAMPLE_UI_TEST": "1"},
	}
	raw, _ = json.Marshal(manifest)
	if err = os.WriteFile(file, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// An opt-in browser test server: all extension requests still use the real manager
// and a real stdio extension, with temporary files and settings isolated by the test.
func TestLocalWebUIBrowserFixture(t *testing.T) {
	output := os.Getenv("LOCAL_WEB_UI_BROWSER_FIXTURE")
	if output == "" {
		t.Skip("browser fixture not requested")
	}
	h, _ := extensionTestHub(t)
	dir := uiPackage(t)
	localUIForWindows(t, dir)
	file := filepath.Join(dir, extension.ManifestFile)
	raw, _ := os.ReadFile(file)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	m["contributes"] = map[string]any{"ui": []any{
		map[string]any{"id": "library", "title": "Library", "placement": "nav_page", "icon": "doc", "upload": map[string]any{"accept": []string{".txt"}, "max_bytes": 20 << 20, "max_files": 2}},
		map[string]any{"id": "reader", "title": "Reading", "placement": "side_panel"},
	}}
	raw, _ = json.Marshal(m)
	if err := os.WriteFile(file, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	code, pv := call(t, h.routes(), "POST", "/api/v1/extensions/-/preview", h.cfg.Token, fmt.Sprintf(`{"source":%q}`, "dir:"+dir))
	if code != 200 {
		t.Fatalf("preview: %d %v", code, pv)
	}
	if code, out := call(t, h.routes(), "POST", "/api/v1/extensions/-/install", h.cfg.Token, fmt.Sprintf(`{"preview_id":%q,"permissions_digest":%q}`, pv["preview_id"], pv["permissions_digest"])); code != 200 {
		t.Fatalf("install: %d %v", code, out)
	}
	waitLong(t, "browser extension ready", func() bool { p := h.extensions.get("example-ui"); return p != nil && p.proc != nil && p.proc.Ready() })
	stop := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("POST /test/stop", func(w http.ResponseWriter, r *http.Request) { close(stop) })
	mux.Handle("/", h.routes())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	defer srv.Close()
	raw, _ = json.Marshal(map[string]string{"url": "http://" + ln.Addr().String(), "token": h.cfg.Token})
	if err = os.WriteFile(output, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stop:
	case <-time.After(20 * time.Minute):
		t.Fatal("browser fixture timed out")
	}
}

func setLocalWebUI(t *testing.T, h *Manager, id string, access extensionWebUI) {
	t.Helper()
	raw, _ := json.Marshal(access)
	if code, out := call(t, h.routes(), "PUT", "/api/v1/extensions/"+id+"/-/local-web-ui", h.cfg.Token, string(raw)); code != 200 {
		t.Fatalf("save web opt-ins: %d %v", code, out)
	}
}

func TestLocalWebUIIsolationAndRevocation(t *testing.T) {
	h, _ := extensionTestHub(t)
	mux, token := h.routes(), h.cfg.Token
	for _, id := range []string{"example-ui", "other-ui"} {
		dir := uploadPackage(t)
		file := filepath.Join(dir, extension.ManifestFile)
		raw, _ := os.ReadFile(file)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		m["id"] = id
		delete(m["contributes"].(map[string]any), "events")
		r := m["runtime"].(map[string]any)
		env, _ := r["env"].(map[string]any)
		if env == nil {
			env = map[string]any{}
		}
		env["EXAMPLE_UI_ID"] = id
		r["env"] = env
		raw, _ = json.Marshal(m)
		if err := os.WriteFile(file, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		code, pv := call(t, mux, "POST", "/api/v1/extensions/-/preview", token, fmt.Sprintf(`{"source":%q}`, "dir:"+dir))
		if code != 200 {
			t.Fatalf("preview: %d %v", code, pv)
		}
		if code, out := call(t, mux, "POST", "/api/v1/extensions/-/install", token, fmt.Sprintf(`{"preview_id":%q,"permissions_digest":%q}`, pv["preview_id"], pv["permissions_digest"])); code != 200 {
			t.Fatalf("install: %d %v", code, out)
		}
		waitLong(t, "extension ready", func() bool { p := h.extensions.get(id); return p != nil && p.proc != nil && p.proc.Ready() })
	}
	setLocalWebUI(t, h, "example-ui", extensionWebUI{FilePicker: true, ChunkUpload: true})
	if h.extensionWebUI(t.Context(), "other-ui").takesFiles() {
		t.Fatal("an opt-in escaped its extension")
	}
	if code, _ := call(t, mux, "POST", "/api/v1/extensions/other-ui/-/ui/list/uploads", token, `{"name":"x.txt","size":1}`); code != 403 {
		t.Fatalf("other extension default: %d", code)
	}
	setLocalWebUI(t, h, "other-ui", extensionWebUI{FilePicker: true, ChunkUpload: true})
	code, up := call(t, mux, "POST", "/api/v1/extensions/example-ui/-/ui/list/uploads", token, `{"name":"a.txt","size":11}`)
	if code != 200 {
		t.Fatalf("start: %d %v", code, up)
	}
	uid := fmt.Sprint(up["id"])
	if code, _, _ := putChunk(t, mux, token, "/api/v1/extensions/other-ui/-/uploads/"+uid+"?offset=0", "hello"); code != 404 {
		t.Fatalf("cross-extension chunk: %d", code)
	}
	if code, _ := call(t, mux, "POST", "/api/v1/extensions/other-ui/-/ui/list", token, fmt.Sprintf(`{"action":"import","uploads":[%q]}`, uid)); code != 404 {
		t.Fatalf("cross-extension claim: %d", code)
	}
	for _, part := range []struct {
		offset int
		text   string
	}{{0, "hello "}, {6, "world"}} {
		if code, out, _ := putChunk(t, mux, token, fmt.Sprintf("/api/v1/extensions/example-ui/-/uploads/%s?offset=%d", uid, part.offset), part.text); code != 200 {
			t.Fatalf("chunk: %d %v", code, out)
		}
	}
	if code, out := call(t, mux, "POST", "/api/v1/extensions/example-ui/-/ui/list", token, fmt.Sprintf(`{"action":"import","uploads":[%q]}`, uid)); code != 200 || out["toast"] != "a.txt(11):hello world:<nil>" {
		t.Fatalf("actual file contents: %d %v", code, out)
	}
	_, pending := call(t, mux, "POST", "/api/v1/extensions/example-ui/-/ui/list/uploads", token, `{"name":"pending.txt","size":1}`)
	for _, access := range []extensionWebUI{{FilePicker: true}, {ChunkUpload: true}, {}} {
		setLocalWebUI(t, h, "example-ui", access)
		if code, _, _ := putChunk(t, mux, token, fmt.Sprintf("/api/v1/extensions/example-ui/-/uploads/%s?offset=0", pending["id"]), "x"); code != 403 {
			t.Fatalf("revoked pending chunk: %d", code)
		}
		if code, _ := call(t, mux, "POST", "/api/v1/extensions/example-ui/-/ui/list", token, fmt.Sprintf(`{"action":"import","uploads":[%q]}`, pending["id"])); code != 403 {
			t.Fatalf("revoked action: %d", code)
		}
	}
	if !h.extensionWebUI(t.Context(), "other-ui").takesFiles() {
		t.Fatal("disabling one extension changed another")
	}
	if code, _ := call(t, mux, "PUT", "/api/v1/extensions/example-ui/-/local-web-ui", deviceToken("reader", roleAnswer), `{"side_panel":true}`); code != 403 {
		t.Fatalf("read-only device changed opt-ins: %d", code)
	}
}
