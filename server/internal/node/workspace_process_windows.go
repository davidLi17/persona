package node

// Windows cannot remove a directory still used as a process's current working
// directory. Check readable processes before Git starts deleting its contents;
// Persona's stopped task terminals are closed by the existing task-space loop.
func workspaceProcessIn(root string) (bool, error) {
	procs, _, err := listWinProcs(func(string) bool { return true })
	if err != nil {
		return false, err
	}
	root = realPath(root)
	for _, proc := range procs {
		if proc.cwd != "" && within(realPath(proc.cwd), root) {
			return true, nil
		}
	}
	return false, nil
}
