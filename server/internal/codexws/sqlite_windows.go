package codexws

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Use the system library: the node may have neither sqlite3.exe nor cgo.
var (
	sqlite   = windows.NewLazySystemDLL("winsqlite3.dll")
	openDB   = sqlite.NewProc("sqlite3_open_v2")
	closeDB  = sqlite.NewProc("sqlite3_close")
	prepare  = sqlite.NewProc("sqlite3_prepare_v2")
	finalize = sqlite.NewProc("sqlite3_finalize")
	step     = sqlite.NewProc("sqlite3_step")
)

func hasRow(path, query string) (bool, error) {
	const (
		readOnly = 1
		row      = 100
		done     = 101
	)
	if err := openDB.Find(); err != nil {
		return false, err
	}
	name, err := windows.BytePtrFromString(path)
	if err != nil {
		return false, err
	}
	var db, stmt uintptr
	rc, _, _ := openDB.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&db)), readOnly, 0)
	if db != 0 {
		defer closeDB.Call(db)
	}
	if rc != 0 {
		return false, fmt.Errorf("open Codex logs: SQLite %d", rc)
	}
	sql, err := windows.BytePtrFromString(query)
	if err != nil {
		return false, err
	}
	rc, _, _ = prepare.Call(db, uintptr(unsafe.Pointer(sql)), uintptr(len(query)), uintptr(unsafe.Pointer(&stmt)), 0)
	if rc != 0 {
		return false, fmt.Errorf("prepare Codex log lookup: SQLite %d", rc)
	}
	defer finalize.Call(stmt)
	rc, _, _ = step.Call(stmt)
	switch rc {
	case row:
		return true, nil
	case done:
		return false, nil
	default:
		return false, fmt.Errorf("read Codex logs: SQLite %d", rc)
	}
}
