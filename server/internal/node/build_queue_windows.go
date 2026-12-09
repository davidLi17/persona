package node

import (
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/sys/windows"
)

//go:embed buildqueue/heavy-queue.ps1
var buildQueueScript []byte

var buildQueueFilesMu sync.Mutex

const buildQueueBinEnv = "PERSONA_BUILD_QUEUE_BIN"

// Native executable shims also work for cmd.exe, Git Bash and programs using
// executable discovery. Hard links share the running binary's disk allocation.
func ensureBuildQueue(nodeDir string) (string, error) {
	if nodeDir == "" || !filepath.IsAbs(nodeDir) {
		return "", errors.New("build queue needs an absolute node directory")
	}
	buildQueueFilesMu.Lock()
	defer buildQueueFilesMu.Unlock()
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	info, err := os.Stat(exe)
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("%x", sha256.Sum256(append(append([]byte{}, buildQueueScript...),
		[]byte(fmt.Sprintf("%s:%d:%d", exe, info.Size(), info.ModTime().UnixNano()))...)))[:16]
	// Stable paths let existing Agents use the current shim after an upgrade,
	// instead of pinning another full server binary for every release.
	root := filepath.Join(nodeDir, "cache", "build-queue", "native")
	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		return "", err
	}
	script := filepath.Join(root, "heavy-queue.ps1")
	if data, err := os.ReadFile(script); err != nil || string(data) != string(buildQueueScript) {
		if err := os.WriteFile(script, buildQueueScript, 0o600); err != nil {
			return "", err
		}
	}
	carrier, linkInfo := exe, info
	for _, name := range []string{"go", "npm", "npx", "pnpm"} {
		path := filepath.Join(bin, name+".exe")
		if current, err := os.Stat(path); err == nil && os.SameFile(linkInfo, current) {
			continue
		}
		tmp, err := os.CreateTemp(bin, "."+name+"-*")
		if err != nil {
			return "", err
		}
		tmpPath := tmp.Name()
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		err = os.Link(carrier, tmpPath)
		if errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) {
			carrier, err = cacheBuildQueueCarrier(exe, root, key)
			if err == nil {
				linkInfo, err = os.Stat(carrier)
			}
			if err == nil {
				err = os.Link(carrier, tmpPath)
			}
		}
		if err != nil {
			return "", fmt.Errorf("build queue shim %s: %w", name, err)
		}
		if err := os.Rename(tmpPath, path); err != nil {
			_ = os.Remove(tmpPath)
			// A running alias may delay replacement on Windows. It uses the
			// same script protocol; a later Agent start retries the replacement.
			if _, exists := os.Stat(path); exists != nil {
				return "", err
			}
		}
	}
	return bin, nil
}

// Hard links cannot span volumes. Keep one copy in the cache in that case;
// all four command names still share one allocation on the destination volume.
func cacheBuildQueueCarrier(exe, root, key string) (string, error) {
	path := filepath.Join(root, "personad.exe")
	stamp := filepath.Join(root, "carrier-key")
	if data, err := os.ReadFile(stamp); err == nil && string(data) == key {
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}
	source, err := os.Open(exe)
	if err != nil {
		return "", err
	}
	defer source.Close()
	tmp, err := os.CreateTemp(root, ".carrier-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, source)
	closeErr := tmp.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	if err := os.WriteFile(stamp, []byte(key), 0600); err != nil {
		return "", err
	}
	return path, nil
}

func withBuildQueueEnv(env []string, nodeDir string) []string {
	if nodeDir == "" {
		return env
	}
	bin, err := ensureBuildQueue(nodeDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Persona build queue unavailable: %v\n", err)
		return env
	}
	path := queueEnvValue(env, "PATH")
	if path == "" {
		path = os.Getenv("PATH")
	}
	out := queueWithoutEnv(env, "PATH", buildQueueBinEnv)
	var dirs []string
	for _, dir := range filepath.SplitList(path) {
		if dir != "" && !strings.EqualFold(filepath.Clean(dir), filepath.Clean(bin)) && !strings.EqualFold(dir, queueEnvValue(env, buildQueueBinEnv)) {
			dirs = append(dirs, dir)
		}
	}
	return append(out, "PATH="+bin+string(os.PathListSeparator)+strings.Join(dirs, string(os.PathListSeparator)), buildQueueBinEnv+"="+bin)
}

// Windows environment names are case insensitive, including the usual Path.
func queueEnvValue(env []string, name string) string {
	for i := len(env) - 1; i >= 0; i-- {
		key, value, _ := strings.Cut(env[i], "=")
		if strings.EqualFold(key, name) {
			return value
		}
	}
	return ""
}

func queueWithoutEnv(env []string, names ...string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		remove := false
		for _, name := range names {
			remove = remove || strings.EqualFold(key, name)
		}
		if !remove {
			out = append(out, kv)
		}
	}
	return out
}

// RunBuildQueueShim handles the executable aliases before normal CLI parsing.
// Only Persona-started environments put these aliases on PATH.
func RunBuildQueueShim() (bool, int) {
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Dir(exe), os.Getenv(buildQueueBinEnv)) {
		return false, 0
	}
	tool := strings.ToLower(strings.TrimSuffix(filepath.Base(exe), ".exe"))
	if tool != "go" && tool != "npm" && tool != "npx" && tool != "pnpm" {
		return false, 0
	}
	// Resolve the real tool without our aliases. Its children keep the queue on
	// PATH; once the outer heavy command owns the mutex they inherit that fact.
	var path []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !strings.EqualFold(filepath.Clean(dir), filepath.Clean(filepath.Dir(exe))) {
			path = append(path, dir)
		}
	}
	env := os.Environ()
	_ = os.Setenv("PATH", strings.Join(path, string(os.PathListSeparator)))
	real, err := exec.LookPath(tool)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return true, 127
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return true, 1
	}
	args := []string{"-NoProfile", "-NonInteractive", "-File", filepath.Join(filepath.Dir(filepath.Dir(exe)), "heavy-queue.ps1"), cwd, real}
	cmd := exec.Command("pwsh", append(args, os.Args[1:]...)...)
	cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = env, os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return true, exit.ExitCode()
		}
		fmt.Fprintln(os.Stderr, err)
		return true, 1
	}
	return true, 0
}
