//go:build !windows

package assistantskills

import "os"

func linkSkillDir(target, link string) error { return os.Symlink(target, link) }
