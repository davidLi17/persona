package assistantskills

import "testing"

func TestBindWindowsPathIdentity(t *testing.T) {
	a := Bind("scope", []Entry{{Name: "example", Source: "user", Path: `C:\Skills\Example\SKILL.md`}})[0]
	b := Bind("scope", []Entry{{Name: "example", Source: "user", Path: `c:/skills/example/./SKILL.md`}})[0]
	if a.ID != b.ID || b.Path != `c:/skills/example/./SKILL.md` {
		t.Fatal("equivalent path spellings must bind once without transmitting the folded key")
	}
	for _, other := range []Entry{{Name: "example", Source: "user", Path: `D:\Skills\Example\SKILL.md`}, {Name: "example", Source: "plugin", Path: a.Path}, {Name: "another", Source: "user", Path: a.Path}} {
		if Bind("scope", []Entry{other})[0].ID == a.ID {
			t.Fatal("different skill environment matched")
		}
	}
	if Bind("scope", []Entry{{Path: "/tmp/Skill"}})[0].ID == Bind("scope", []Entry{{Path: "/tmp/skill"}})[0].ID {
		t.Fatal("Unix paths must preserve case")
	}
}
