package devices

import "testing"

func TestUsageWindowsDirectories(t *testing.T) {
	for _, dir := range []string{`C:\Work\App`, `c:/Work/App`, `\\Server\Share\App`, `//Server/Share/App`, `~\Code`} {
		if !usableDir(dir) {
			t.Errorf("valid node usage directory dropped: %q", dir)
		}
	}
	for _, dir := range []string{`C:relative`, "https://example.com/repo", `relative\path`} {
		if usableDir(dir) {
			t.Errorf("invalid usage directory accepted: %q", dir)
		}
	}
}
