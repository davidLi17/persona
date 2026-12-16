package nodeproto

// GitHunks means git.stage understands patch and discard. Never send these fields
// to nodes without this announcement: older nodes silently stage entire files.
const GitHunks = "git_hunks_v1"

func init() { Announced = append(Announced, GitHunks) }
