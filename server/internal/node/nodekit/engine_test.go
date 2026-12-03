package nodekit

import "testing"

func TestShellProgram(t *testing.T) {
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"-zsh", true},
		{"/bin/bash", true},
		{`C:\Program Files\Git\bin\-BASH.EXE`, true},
		{"C:/Program Files/Git/usr/bin/Sh.Exe", true},
		{`C:\Fixture/PowerShell\PWSH.EXE`, true},
		{"", false},
		{`C:\Fixture\bash.exe.old`, false},
		{`C:\Fixture\node.EXE`, false},
		{`C:\Fixture\cmd.exe`, false},
	} {
		if got := ShellProgram(tc.name); got != tc.want {
			t.Errorf("ShellProgram(%q) = %t, want %t", tc.name, got, tc.want)
		}
	}
}
