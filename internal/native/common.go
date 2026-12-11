package native

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dsh-wake/internal/config"
)

const (
	HostName = "dsh_wake"
	// AllowedExtensionID must match browser_specific_settings.gecko.id of the extension.
	AllowedExtensionID = "dsh-sidebar-wake@local.addon"
	maxMessageBytes    = 1024 * 1024
)

type Manifest struct {
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	Path              string   `json:"path"`
	Type              string   `json:"type"`
	AllowedExtensions []string `json:"allowed_extensions"`
}

type PageContext struct {
	Enabled   bool   `json:"enabled"`
	Title     string `json:"title,omitempty"`
	URL       string `json:"url,omitempty"`
	Selection string `json:"selection,omitempty"`
	Text      string `json:"text,omitempty"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
}

type Request struct {
	Action    string `json:"action"`
	Enabled   bool   `json:"enabled,omitempty"`
	Title     string `json:"title,omitempty"`
	URL       string `json:"url,omitempty"`
	Selection string `json:"selection,omitempty"`
	Text      string `json:"text,omitempty"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
}

type Response struct {
	OK          bool   `json:"ok"`
	Running     bool   `json:"running,omitempty"`
	State       string `json:"state,omitempty"`
	URL         string `json:"url,omitempty"`
	BridgeToken string `json:"bridgeToken,omitempty"`
	Version     string `json:"version,omitempty"`
	Error       string `json:"error,omitempty"`
}

// ManifestPath is the canonical copy of the native host manifest.
func ManifestPath() (string, error) {
	dshHome, err := config.DshHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dshHome, "dsh-wake-native-host.json"), nil
}

func buildManifest(exePath string) (Manifest, error) {
	absExe, err := filepath.Abs(exePath)
	if err != nil {
		return Manifest{}, err
	}
	return Manifest{
		Name:              HostName,
		Description:       "On-demand launcher for DeepSeek Harness (dsh-wake)",
		Path:              absExe,
		Type:              "stdio",
		AllowedExtensions: []string{AllowedExtensionID},
	}, nil
}

// Register writes the native host manifest and makes browsers aware of it
// (registry on Windows, per-browser manifest directories on macOS/Linux).
// It returns the locations that were registered.
func Register(exePath string) ([]string, error) {
	m, err := buildManifest(exePath)
	if err != nil {
		return nil, err
	}
	if err := ensureExecutable(m.Path); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')

	canonical, err := ManifestPath()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(canonical), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(canonical, data, 0o644); err != nil {
		return nil, err
	}
	return registerPlatform(canonical, data)
}

// Unregister removes everything Register created.
func Unregister() error {
	if p, err := ManifestPath(); err == nil {
		_ = os.Remove(p)
	}
	return unregisterPlatform()
}

func ReadFrame(r io.Reader) ([]byte, error) {
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(lenBuf[:])
	if n == 0 || n > maxMessageBytes {
		return nil, fmt.Errorf("invalid native message length: %d", n)
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	return payload, nil
}

func WriteFrame(w io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(data)))
	if _, err := w.Write(lenBuf[:]); err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// ReadBridgeToken returns the shared secret between the extension and the
// local proxy, generating it on first use.
func ReadBridgeToken() string {
	p, err := config.BridgeTokenPath()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(p)
	if err == nil {
		if tok := strings.TrimSpace(string(data)); tok != "" {
			return tok
		}
	}
	b := make([]byte, 32)
	if _, rErr := rand.Read(b); rErr != nil {
		return ""
	}
	tok := hex.EncodeToString(b)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, []byte(tok+"\n"), 0o600)
	return tok
}

func ActivePagePath() (string, error) {
	dshHome, err := config.DshHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dshHome, "active-page.json"), nil
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func WriteActivePage(ctx PageContext) error {
	p, err := ActivePagePath()
	if err != nil {
		return err
	}
	ctx.Title = truncateRunes(strings.TrimSpace(ctx.Title), 500)
	ctx.URL = truncateRunes(strings.TrimSpace(ctx.URL), 2048)
	ctx.Selection = truncateRunes(strings.TrimSpace(ctx.Selection), 4000)
	ctx.Text = truncateRunes(ctx.Text, 24000)
	if ctx.UpdatedAt == 0 {
		ctx.UpdatedAt = time.Now().UnixMilli()
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(ctx)
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func ClearActivePage() {
	if p, err := ActivePagePath(); err == nil {
		_ = os.Remove(p)
	}
}

func ProbeStatus(baseURL string) (string, bool) {
	client := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := client.Get(baseURL + "/_wake/api/status")
	if err != nil {
		return "stopped", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "stopped", false
	}
	var st struct {
		State string `json:"state"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return "stopped", false
	}
	return st.State, true
}

func PostWake(targetURL string, bridgeToken string) error {
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	req, err := http.NewRequest(http.MethodPost, targetURL, bytes.NewReader([]byte("{}")))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if bridgeToken != "" {
		req.Header.Set("X-Wake-Token", bridgeToken)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}
