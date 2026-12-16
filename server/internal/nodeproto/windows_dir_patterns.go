package nodeproto

// WindowsDirPatterns means folder rules accept drive and complete share paths.
// An older node keeps its existing pattern syntax and is never sent a new rule on that assumption.
const WindowsDirPatterns = "windows_dir_patterns_v1"

func init() { Announced = append(Announced, WindowsDirPatterns) }
