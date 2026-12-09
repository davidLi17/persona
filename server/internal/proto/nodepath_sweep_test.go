package proto

import "testing"

func TestNodePathOperationsWindows(t *testing.T) {
	for _, tt := range []struct{ path, root, rel string }{
		{`c:/Code/App/./src/../File.go`, `C:\code\app\`, "File.go"},
		{`C:\File.go`, `c:/`, "File.go"},
		{`//Server/Share/App/File.go`, `\\server\share\app`, "File.go"},
		{`\\Server\Share\..\File.go`, `//server/share`, "File.go"},
		{`C:\Code\App`, `c:/code/app/`, ""},
		{`/tmp/a\b/file`, `/tmp/a\b`, "file"},
		{`/file`, `/`, "file"},
	} {
		if got, ok := NodeRelative(tt.path, tt.root); !ok || got != tt.rel {
			t.Errorf("NodeRelative(%q, %q) = %q, %v; want %q", tt.path, tt.root, got, ok, tt.rel)
		}
		if !NodeWithin(tt.path, tt.root) {
			t.Errorf("NodeWithin(%q, %q) = false", tt.path, tt.root)
		}
	}
	for _, tt := range [][2]string{{`C:\app2`, `C:\app`}, {`D:\app`, `C:\app`}, {`//server/other/app`, `\\server\share`}, {`C:\app\..\other`, `C:\app`}, {`/tmp/a/b`, `/tmp/a\b`}, {`/tmp/App`, `/tmp/app`}, {"", ""}, {"/tmp", ""}} {
		if NodeWithin(tt[0], tt[1]) || NodeSame(tt[0], tt[1]) {
			t.Errorf("unrelated paths matched: %q, %q", tt[0], tt[1])
		}
	}
	for _, tt := range [][3]string{
		{`C:\Code\App`, `C:\Code`, "App"}, {`C:\file`, `C:\`, "file"},
		{`C:\`, `C:\`, "C:"}, {`//server/share`, `\\server\share`, "share"},
		{`\\server\share\file`, `\\server\share`, "file"}, {`/a/b\c`, "/a", `b\c`},
	} {
		if NodeDir(tt[0]) != tt[1] || NodeBase(tt[0]) != tt[2] {
			t.Errorf("parent/name of %q = %q, %q; want %q, %q", tt[0], NodeDir(tt[0]), NodeBase(tt[0]), tt[1], tt[2])
		}
	}
}

func TestNodeHomeAndFilterWindows(t *testing.T) {
	if got := ExpandHome(`~\code/app`, `c:/Users/Me`); got != `C:\Users\Me\code\app` {
		t.Fatal(got)
	}
	if got := HomeNamed(`D:\RealHome\code\app`, `c:/Users/Me`, `d:/realhome/`); got != `C:\Users\Me\code\app` {
		t.Fatal(got)
	}
	f := AgentFilter{AddedDirs: []string{`~/code`}}
	if !f.Matches("claude", SessionMarks{AddedDirs: []string{`c:\users\ME\Code\app`}}, `C:/Users/Me`) || f.Matches("claude", SessionMarks{AddedDirs: []string{`c:\users\ME\Code2`}}, `C:/Users/Me`) {
		t.Fatal("Windows directory filter did not compare whole components")
	}
}
