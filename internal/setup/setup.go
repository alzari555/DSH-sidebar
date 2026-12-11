// Package setup prepares a machine for dsh-wake: it makes sure DeepSeek
// Harness and pnpm are installed and creates the dedicated "wake" profile with
// the bundled active-page plugin (and the optional GenUI plugin).
package setup

import (
	"bufio"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"dsh-wake/internal/config"
	"dsh-wake/internal/dshenv"
	"dsh-wake/internal/proc"
)

//go:embed plugin/*
var pluginFS embed.FS

const (
	genuiPackage  = "@changfenhuang/dsh-genui"
	pluginPackage = "dsh-active-page"
)

// Status is a cheap, side-effect-free snapshot of what is already in place.
type Status struct {
	NodeOK       bool   `json:"nodeOk"`
	DshOK        bool   `json:"dshOk"`
	PnpmOK       bool   `json:"pnpmOk"`
	ProfileReady bool   `json:"profileReady"`
	NodePath     string `json:"nodePath,omitempty"`
	DshBin       string `json:"dshBin,omitempty"`
}

func Check(cfg config.Config) Status {
	var st Status
	if p, err := dshenv.FindNode(); err == nil {
		st.NodeOK, st.NodePath = true, p
	}
	if b, err := dshenv.FindDSHBin(); err == nil {
		st.DshOK, st.DshBin = true, b
	}
	_, st.PnpmOK = dshenv.LookPath("pnpm")
	st.ProfileReady = profileHasPlugin(cfg.Profile)
	return st
}

func dshHome() string {
	h, err := config.DshHomeDir()
	if err != nil {
		return ""
	}
	return h
}

func profileHasPlugin(profile string) bool {
	data, err := os.ReadFile(filepath.Join(dshHome(), "profiles", profile, "package.json"))
	if err != nil {
		return false
	}
	var pkg struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if json.Unmarshal(data, &pkg) != nil {
		return false
	}
	_, ok := pkg.Dependencies[pluginPackage]
	return ok
}

// ExtractPlugin writes the bundled plugin to ~/.dsh/dsh-wake/plugin and returns its path.
func ExtractPlugin() (string, error) {
	dir := filepath.Join(dshHome(), "dsh-wake", "plugin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	entries, err := pluginFS.ReadDir("plugin")
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		data, err := pluginFS.ReadFile("plugin/" + e.Name())
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), data, 0o644); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func runLogged(logf func(string), env []string, name string, args ...string) error {
	logf("$ " + name + " " + strings.Join(args, " "))
	cmd := exec.Command(name, args...)
	cmd.Env = env
	proc.ConfigureCmd(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(io.Reader(stdout))
	sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			logf(line)
		}
	}
	return cmd.Wait()
}

// Run performs the one-time setup. Safe to repeat.
func Run(cfg config.Config, withGenUI bool, logf func(string)) error {
	node, err := dshenv.FindNode()
	if err != nil {
		return err
	}
	env := dshenv.WithToolPath(os.Environ(), node)

	if _, err := dshenv.FindDSHBin(); err != nil {
		npm, ok := dshenv.LookPath("npm")
		if !ok {
			return fmt.Errorf("npm no encontrado; reinstala Node.js desde https://nodejs.org")
		}
		logf("Instalando DeepSeek Harness (@deepseek-ai/dsh)...")
		if err := runLogged(logf, env, npm, "install", "-g", "@deepseek-ai/dsh@latest"); err != nil {
			return fmt.Errorf("no se pudo instalar @deepseek-ai/dsh: %w (en Linux/macOS puede requerir `npm config set prefix ~/.npm-global`)", err)
		}
	}
	dshBin, err := dshenv.FindDSHBin()
	if err != nil {
		return err
	}

	if _, ok := dshenv.LookPath("pnpm"); !ok {
		logf("Habilitando pnpm...")
		if corepack, ok := dshenv.LookPath("corepack"); ok {
			_ = runLogged(logf, env, corepack, "enable", "pnpm")
		}
		if _, ok := dshenv.LookPath("pnpm"); !ok {
			if npm, ok := dshenv.LookPath("npm"); ok {
				if err := runLogged(logf, env, npm, "install", "-g", "pnpm"); err != nil {
					return fmt.Errorf("no se pudo instalar pnpm: %w", err)
				}
			}
		}
	}
	if pnpm, ok := dshenv.LookPath("pnpm"); ok {
		env = dshenv.WithToolPath(env, pnpm)
	}

	pluginDir, err := ExtractPlugin()
	if err != nil {
		return fmt.Errorf("no se pudo preparar el plugin: %w", err)
	}
	logf("Instalando plugin dsh-active-page en el perfil '" + cfg.Profile + "'...")
	if err := runLogged(logf, env, node, dshBin, "plugin", "--profile", cfg.Profile, "add", "link:"+pluginDir); err != nil {
		return fmt.Errorf("no se pudo instalar dsh-active-page: %w", err)
	}
	if withGenUI {
		logf("Instalando GenUI (opcional)...")
		if err := runLogged(logf, env, node, dshBin, "plugin", "--profile", cfg.Profile, "add", genuiPackage); err != nil {
			logf("Aviso: GenUI no se pudo instalar (continuamos sin el): " + err.Error())
		}
	}
	logf("Listo.")
	return nil
}
