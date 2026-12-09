package identity

import "testing"

func TestWindowsStateDirectoryCase(t *testing.T) {
	for _, p := range []string{`C:\Users\ME\.PERSONA\ASSISTANT`, `c:/Users/Me/.Persona/Health`, `\\server\share\.PERSONA\HEALTH`} {
		if !IsAssistantDirOf(p, "") {
			t.Errorf("state directory not recognized: %q", p)
		}
	}
	if !InHealthSpace(`C:\Users\ME\.PERSONA\HEALTH\reports`) || InHealthSpace(`/tmp/.PERSONA/HEALTH/reports`) {
		t.Fatal("state recognition did not follow the node's case rules")
	}
}
