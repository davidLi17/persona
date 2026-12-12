package codexws

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestDetect(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "logs_2.sqlite")
	turn := Turn{Home: home, ThreadID: "chat", TurnID: "turn", PID: 42, Started: time.Unix(100, 123)}
	if hit, err := Detect(turn); hit || err == nil {
		t.Fatal("missing logs should leave the streak unchanged")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("read created the database")
	}
	// Keep a writer open to exercise read-only access to uncheckpointed WAL data.
	name, err := windows.BytePtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	var db uintptr
	const createReadWrite = 6
	rc, _, _ := openDB.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&db)), createReadWrite, 0)
	if db != 0 {
		defer closeDB.Call(db)
	}
	if rc != 0 {
		t.Fatalf("create: SQLite %d", rc)
	}
	exec := func(sql string) {
		t.Helper()
		p, err := windows.BytePtrFromString(sql)
		if err != nil {
			t.Fatal(err)
		}
		if code, _, _ := sqlite.NewProc("sqlite3_exec").Call(db, uintptr(unsafe.Pointer(p)), 0, 0, 0); code != 0 {
			t.Fatalf("seed logs: SQLite %d", code)
		}
	}
	const body = `session_loop{}:run_sampling_request{turn_id=turn model=test}:handle_response_stream_error{request=Sampling}: falling back to HTTP reason="io"`
	exec(`PRAGMA journal_mode=WAL;
	CREATE TABLE logs(thread_id TEXT,process_uuid TEXT,ts INTEGER,ts_nanos INTEGER,level TEXT,target TEXT,feedback_log_body TEXT);
	CREATE INDEX idx_logs_thread_id_ts ON logs(thread_id,ts DESC,ts_nanos DESC);
	INSERT INTO logs VALUES
	('chat','pid:42:id',100,122,'WARN','codex_core::client','` + body + `'),
	('other','pid:42:id',100,124,'WARN','codex_core::client','` + body + `'),
	('chat','pid:420:id',100,124,'WARN','codex_core::client','` + body + `'),
	('chat','pid:42:id',100,124,'WARN','tool','` + body + `'),
	('chat','pid:42:id',100,124,'INFO','codex_core::client','` + body + `'),
	('chat','pid:42:id',100,124,'WARN','codex_core::client','prewarm failed: falling back to HTTP'),
	('chat','pid:42:id',100,124,'WARN','codex_core::client','request_timeout');`)
	check := func(turn Turn, want bool) {
		t.Helper()
		if got, err := Detect(turn); err != nil || got != want {
			t.Fatalf("Detect(%+v) = %t, %v; want %t", turn, got, err, want)
		}
	}
	check(turn, false)
	exec(`INSERT INTO logs VALUES ('chat','pid:42:id',100,124,'WARN','codex_core::client','` + body + `');`)
	check(turn, true)
	turn.TurnID = "turn-2"
	check(turn, false)
	turn.TurnID = ""
	check(turn, true)
	turn.Started = time.Unix(100, 125)
	check(turn, false)
}
