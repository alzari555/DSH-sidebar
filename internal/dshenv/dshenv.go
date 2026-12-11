// Package dshenv locates Node.js, npm/pnpm and the installed DeepSeek Harness
// CLI on Windows, macOS and Linux. Browsers launch native hosts with a minimal
// PATH, so common install locations are searched in addition to PATH.
package dshenv

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const dshPackage = "@deepseek-ai/dsh"

func exeNames(name string) []string {
	if runtime.GOOS == "windows" {
		return []string{name + ".exe", name + ".cmd", name + ".bat", name}
	}
	return []string{name}
}

func extraBinDirs() []string {
	home, _ := os.UserHomeDir()
	var dirs []string
	if runtime.GOOS == "windows" {
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
			if v := os.Getenv(env); v != "" {
				dirs = append(dirs, filepath.Join(v, "nodejs"))
			}
		}
		if v := os.Getenv("APPDATA"); v != "" {
			dirs = append(dirs, filepath.Join(v, "npm"))
		}
		if v := os.Getenv("LOCALAPPDATA"); v != "" {
			dirs = append(dirs, filepath.Join(v, "pnpm"), filepath.Join(v, "Volta", "bin"))
		}
		return dirs
	}
	dirs = []string{"/usr/local/bin", "/opt/homebrew/bin", "/usr/bin", "/snap/bin"}
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".volta", "bin"),
			filepath.Join(home, ".local", "share", "pnpm"),
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".npm-global", "bin"),
			filepath.Join(home, "n", "bin"),
			filepath.Join(home, ".fnm", "aliases", "default", "bin"),
		)
		if m, _ := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "*", "bin")); len(m) > 0 {
			dirs = append(dirs, m...)
		}
	}
	return dirs
}

// LookPath finds an executable on PATH or in common install locations.
func LookPath(name string) (string, bool) {
	if p, err := exec.LookPath(name); err == nil {
		return p, true
	}
	for _, d := range extraBinDirs() {
		for _, n := range exeNames(name) {
			p := filepath.Join(d, n)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p, true
			}
		}
	}
	return "", false
}

// FindNode returns the node executable.
func FindNode() (string, error) {
	if p, ok := LookPath("node"); ok {
		return p, nil
	}
	return "", fmt.Errorf("Node.js no encontrado (instala Node 24+ desde https://nodejs.org)")
}

func dshBinInRoot(root string) string {
	cand := filepath.Join(root, "@deepseek-ai", "dsh", "lib", "bin.js")
	if st, err := os.Stat(cand); err == nil && !st.IsDir() {
		return cand
	}
	return ""
}

func globalRoot(tool string) string {
	p, ok := LookPath(tool)
	if !ok {
		return ""
	}
	cmd := exec.Command(p, "root", "-g")
	cmd.Env = WithToolPath(os.Environ(), p)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// FindDSHBin returns the path of @deepseek-ai/dsh/lib/bin.js.
func FindDSHBin() (string, error) {
	if p, ok := LookPath("dsh"); ok {
		if real, err := filepath.EvalSymlinks(p); err == nil && filepath.Base(real) == "bin.js" {
			return real, nil
		}
		// npm global layout on Windows: <prefix>\dsh.cmd next to <prefix>\node_modules
		if b := dshBinInRoot(filepath.Join(filepath.Dir(p), "node_modules")); b != "" {
			return b, nil
		}
		// npm global layout on Unix: <prefix>/bin/dsh -> <prefix>/lib/node_modules
		if b := dshBinInRoot(filepath.Join(filepath.Dir(p), "..", "lib", "node_modules")); b != "" {
			return filepath.Clean(b), nil
		}
	}
	for _, tool := range []string{"npm", "pnpm"} {
		if root := globalRoot(tool); root != "" {
			if b := dshBinInRoot(root); b != "" {
				return b, nil
			}
		}
	}
	return "", fmt.Errorf("DeepSeek Harness (%s) no esta instalado", dshPackage)
}

// WithToolPath prepends the directory of a tool to PATH so child processes
// (dsh spawns pnpm/node itself) resolve the same toolchain even when the
// browser started us with a minimal environment.
func WithToolPath(env []string, tool string) []string {
	dir := filepath.Dir(tool)
	sep := string(os.PathListSeparator)
	out := make([]string, 0, len(env)+1)
	found := false
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if ok && strings.EqualFold(k, "PATH") {
			out = append(out, k+"="+dir+sep+v)
			found = true
			continue
		}
		out = append(out, kv)
	}
	if !found {
		out = append(out, "PATH="+dir)
	}
	return out
}
