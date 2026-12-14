package extmgr

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/extension"
)

// uploadPackage is uiPackage whose notes page (list) takes .txt files of at most 20 bytes, two at a time.
func uploadPackage(t *testing.T) string {
	t.Helper()
	dir := uiPackage(t)
	file := filepath.Join(dir, extension.ManifestFile)
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const list = `{"id": "list", "title": "笔记", "placement": "extension_page"}`
	if !strings.Contains(string(raw), list) {
		t.Fatal("uiPackage changed: no notes page to take files")
	}
	raw = []byte(strings.Replace(string(raw), list,
		`{"id": "list", "title": "笔记", "placement": "extension_page", "upload": {"accept": [".txt", ".md"], "max_bytes": 20, "max_files": 2}}`, 1))
	if err := os.WriteFile(file, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	localUIForWindows(t, dir)
	return dir
}

func putChunk(t *testing.T, h http.Handler, token, path, body string) (int, map[string]any, string) {
	t.Helper()
	req := httptest.NewRequest("PUT", path, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/octet-stream")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	code, out := w.Code, map[string]any{}
	_ = jsonUnmarshal(w.Body.Bytes(), &out)
	return code, out, w.Header().Get("Upload-Offset")
}

// Files from the user: an upload is held to the page's declaration, its chunks come in order, and the finished
// files reach ui.action in the extension's own data directory, gone once it returns.
func TestExtensionUploads(t *testing.T) {
	h, _ := extensionTestHub(t)
	mux := h.routes()
	master := h.cfg.Token
	code, preview := call(t, mux, "POST", "/api/v1/extensions/-/preview", master, fmt.Sprintf(`{"source":%q}`, "dir:"+uploadPackage(t)))
	if code != 200 || !strings.Contains(fmt.Sprint(preview["permissions"]), "笔记：.txt、.md，每个不超过 20 B") {
		t.Fatalf("upload consent: %d %v", code, preview["permissions"])
	}
	if code, out := call(t, mux, "POST", "/api/v1/extensions/-/install", master,
		fmt.Sprintf(`{"preview_id":%q,"permissions_digest":%q}`, preview["preview_id"], preview["permissions_digest"])); code != 200 {
		t.Fatalf("install: %d %v", code, out)
	}
	waitLong(t, "the extension up", func() bool {
		hp := h.extensions.get("example-ui")
		return hp != nil && hp.proc != nil && hp.proc.Ready()
	})
	if code, out := call(t, mux, "POST", "/api/v1/extensions/example-ui/-/ui/list/uploads", master, `{"name":"closed.txt","size":1}`); code != 403 {
		t.Fatalf("uploads must default off: %d %v", code, out)
	}
	setLocalWebUI(t, h, "example-ui", extensionWebUI{FilePicker: true, ChunkUpload: true})
	_, listed := call(t, mux, "GET", "/api/v1/extensions/-/ui?placement=extension_page&platform=web", master, "")
	if !strings.Contains(fmt.Sprint(listed["ui"]), "upload:map[accept:[.txt .md] max_bytes:20 max_files:2]") {
		t.Fatalf("the page's upload is listed: %v", listed)
	}
	start := func(ui, name string, size int) (int, map[string]any) {
		return call(t, mux, "POST", "/api/v1/extensions/example-ui/-/ui/"+ui+"/uploads", master, fmt.Sprintf(`{"name":%q,"size":%d}`, name, size))
	}
	for _, c := range []struct {
		ui, name string
		size     int
		code     int
	}{
		{"list", "book.epub", 5, http.StatusUnsupportedMediaType},
		{"list", "a.txt", 21, http.StatusRequestEntityTooLarge},
		{"list", "a.txt", -1, http.StatusRequestEntityTooLarge},
		{"list", "../..", 5, http.StatusBadRequest},
		{"home", "a.txt", 5, http.StatusNotFound}, // a page that takes no files
		{"list", "x.txt", 5, http.StatusOK},
	} {
		if code, out := start(c.ui, c.name, c.size); code != c.code {
			t.Errorf("%s %s %d: %d %v, want %d", c.ui, c.name, c.size, code, out, c.code)
		}
	}
	code, a := start("list", "dir/../Notes.TXT", 11)
	if code != 200 || a["name"] != "Notes.TXT" || a["chunk_bytes"] != float64(uploadChunkMost) {
		t.Fatalf("start: %d %v", code, a)
	}
	put := "/api/v1/extensions/example-ui/-/uploads/" + a["id"].(string)
	if code, _, at := putChunk(t, mux, master, put+"?offset=3", "lo"); code != http.StatusConflict || at != "0" {
		t.Fatalf("a chunk out of order: %d at %q", code, at)
	}
	if code, out, _ := putChunk(t, mux, master, put+"?offset=0", "hello "); code != 200 || out["received"] != float64(6) {
		t.Fatalf("first chunk: %d %v", code, out)
	}
	act := func(uploads string) (int, map[string]any) {
		return call(t, mux, "POST", "/api/v1/extensions/example-ui/-/ui/list", master, `{"action":"import","uploads":[`+uploads+`]}`)
	}
	if code, out := act(fmt.Sprintf("%q", a["id"])); code != http.StatusConflict || out["code"] != "upload_unfinished" {
		t.Fatalf("an unfinished upload was used: %d %v", code, out)
	}
	if code, _, _ := putChunk(t, mux, master, put+"?offset=6", "world, and more"); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("more than the file has left: %d", code)
	}
	if code, out, _ := putChunk(t, mux, master, put+"?offset=6", "world"); code != 200 || out["received"] != float64(11) {
		t.Fatalf("last chunk: %d %v", code, out)
	}
	_, b := start("list", "b.md", 0)
	if code, out := act(fmt.Sprintf("%q,%q,%q", a["id"], b["id"], "up_nope")); code != http.StatusBadRequest {
		t.Fatalf("three files where two are taken: %d %v", code, out)
	}
	if code, out := call(t, mux, "POST", "/api/v1/extensions/example-ui/-/ui/home", master, fmt.Sprintf(`{"action":"save","uploads":[%q]}`, a["id"])); code != http.StatusBadRequest {
		t.Fatalf("another page took the files: %d %v", code, out)
	}
	code, out := act(fmt.Sprintf("%q,%q", a["id"], b["id"]))
	if code != 200 || out["toast"] != "Notes.TXT(11):hello world:<nil> b.md(0)::<nil>" {
		t.Fatalf("the action with its files: %d %v", code, out)
	}
	dir := filepath.Join(h.extensions.reg.DataDir("example-ui"), uploadDir)
	for _, e := range mustReadDir(t, dir) {
		if e != a["id"].(string) && e != b["id"].(string) && strings.HasPrefix(e, "up_") && !strings.HasSuffix(e, ".part") {
			t.Fatalf("left behind after the action: %s", e)
		}
		if e == a["id"].(string)+".part" || e == b["id"].(string)+".part" || e == a["id"].(string) || e == b["id"].(string) {
			t.Fatalf("left behind after the action: %s", e)
		}
	}
	if code, _ := act(fmt.Sprintf("%q", a["id"])); code != http.StatusNotFound {
		t.Fatalf("an upload used twice: %d", code)
	}
	// unused uploads expire, with their files
	_, c := start("list", "c.txt", 3)
	h.uploads.now = func() time.Time { return time.Now().Add(uploadExpiry + time.Minute) }
	start("list", "d.txt", 3)
	if code, _, _ := putChunk(t, mux, master, "/api/v1/extensions/example-ui/-/uploads/"+c["id"].(string)+"?offset=0", "abc"); code != http.StatusNotFound {
		t.Fatalf("an expired upload took a chunk: %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, c["id"].(string)+".part")); !os.IsNotExist(err) {
		t.Fatalf("an expired upload's file stays: %v", err)
	}
}

func TestUploadQuota(t *testing.T) {
	h, _ := extensionTestHub(t)
	mux := h.routes()
	master := h.cfg.Token
	_, pv := call(t, mux, "POST", "/api/v1/extensions/-/preview", master, fmt.Sprintf(`{"source":%q}`, "dir:"+uploadPackage(t)))
	call(t, mux, "POST", "/api/v1/extensions/-/install", master, fmt.Sprintf(`{"preview_id":%q,"permissions_digest":%q}`, pv["preview_id"], pv["permissions_digest"]))
	waitLong(t, "the extension up", func() bool {
		hp := h.extensions.get("example-ui")
		return hp != nil && hp.proc != nil && hp.proc.Ready()
	})
	setLocalWebUI(t, h, "example-ui", extensionWebUI{FilePicker: true, ChunkUpload: true})
	for i := range uploadPendingMost + 1 {
		code, out := call(t, mux, "POST", "/api/v1/extensions/example-ui/-/ui/list/uploads", master, fmt.Sprintf(`{"name":"n%d.txt","size":1}`, i))
		if want := map[bool]int{true: 200, false: http.StatusTooManyRequests}[i < uploadPendingMost]; code != want {
			t.Fatalf("upload %d: %d %v, want %d", i, code, out, want)
		}
	}
}

func TestUploadName(t *testing.T) {
	for in, want := range map[string]string{
		"book.epub":                       "book.epub",
		`C:\Users\me\书.txt`:               "书.txt",
		"a/b/../c.txt":                    "c.txt",
		"..":                              "",
		".hidden.txt":                     "hidden.txt",
		"tab\tin\x00name.txt":             "tabinname.txt",
		strings.Repeat("长", 100) + ".txt": strings.Repeat("长", 83) + ".txt",
	} {
		if got := uploadName(in); got != want {
			t.Errorf("uploadName(%q) = %q, want %q", in, got, want)
		}
	}
}

func mustReadDir(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	t.Logf("%s: %v", dir, out)
	return out
}

func TestUploadDirectoryIsolation(t *testing.T) {
	data := filepath.Join(t.TempDir(), "plugin-data")
	outside := t.TempDir()
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(data, uploadDir)
	if runtime.GOOS == "windows" {
		cmd := exec.Command("pwsh", "-NoProfile", "-NonInteractive", "-Command", "New-Item -ItemType Junction -Path $env:UPLOAD_TEST_LINK -Target $env:UPLOAD_TEST_TARGET | Out-Null")
		cmd.Env = append(os.Environ(), "UPLOAD_TEST_LINK="+link, "UPLOAD_TEST_TARGET="+outside)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("junction: %s %v", out, err)
		}
	} else if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if root, err := openUploadRoot(filepath.Join(data, uploadDir)); err == nil {
		root.Close()
		t.Fatal("an upload directory escaped into another directory")
	}
}

func TestStaleUploadsKeepUnrelatedData(t *testing.T) {
	data := filepath.Join(t.TempDir(), "plugin-data", uploadDir)
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(data, "keep.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(keep, old, old); err != nil {
		t.Fatal(err)
	}
	cleanStaleUploads(data, time.Now().Add(-time.Hour), nil)
	if got, err := os.ReadFile(keep); err != nil || string(got) != "keep" {
		t.Fatalf("unrelated data: %s %v", got, err)
	}
}
