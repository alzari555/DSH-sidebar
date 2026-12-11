package proxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"dsh-wake/internal/config"
	"dsh-wake/internal/manager"
	"dsh-wake/internal/proc"
)

type noopRunner struct{}

func (noopRunner) StartDSH(_ context.Context, _ string, _ int, _ string, _ func(string)) (*proc.Job, *exec.Cmd, error) {
	return nil, nil, nil
}

func newTestHandler(t *testing.T) *Handler {
	t.Helper()
	mgr, err := manager.New(config.Default(), "", noopRunner{}, nil)
	if err != nil {
		t.Fatalf("manager.New failed: %v", err)
	}
	return NewHandler(mgr, func() string { return "secret-bridge-token" })
}

func TestHostAndOriginGuards(t *testing.T) {
	h := newTestHandler(t)

	// Bad Host -> 403
	req := httptest.NewRequest(http.MethodGet, "http://evil.example:43180/_wake/api/status", nil)
	req.Host = "evil.example:43180"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for untrusted host, got %d", rec.Code)
	}

	// Bad Origin -> 403
	req2 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:43180/", nil)
	req2.Host = "127.0.0.1:43180"
	req2.Header.Set("Origin", "https://evil.example")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for untrusted origin, got %d", rec2.Code)
	}

	// Extension Origin on /_wake/api/status -> 200 + CORS + CSP frame-ancestors
	req3 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:43180/_wake/api/status", nil)
	req3.Host = "127.0.0.1:43180"
	req3.Header.Set("Origin", "moz-extension://test-uuid")
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 for extension status, got %d", rec3.Code)
	}
	if got := rec3.Header().Get("Content-Security-Policy"); got != cspFrameAncestors {
		t.Fatalf("unexpected CSP: %q", got)
	}
	if got := rec3.Header().Get("Access-Control-Allow-Origin"); got != "moz-extension://test-uuid" {
		t.Fatalf("unexpected ACAO: %q", got)
	}
}

func TestWakeEnterAuthAndInjectSidebarAssets(t *testing.T) {
	h := newTestHandler(t)

	// Invalid token -> 401
	reqBad := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:43180/_wake/enter?token=wrong", nil)
	reqBad.Host = "127.0.0.1:43180"
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", recBad.Code)
	}

	// Valid token -> 303 + cookie + unlocked sidebar
	reqOK := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:43180/_wake/enter?token=secret-bridge-token", nil)
	reqOK.Host = "127.0.0.1:43180"
	recOK := httptest.NewRecorder()
	h.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d", recOK.Code)
	}
	if !h.isSidebarUnlocked() {
		t.Fatalf("expected sidebarUnlocked=true")
	}

	// Inject sidebar CSS cleanly (without floating bottom button)
	html := []byte("<html><head><title>DSH</title></head><body><div id='root'></div></body></html>")
	patched := string(injectSidebarAssets(html, ".test{color:red}"))
	if !strings.Contains(patched, `id="dsh-sidebar-polish"`) {
		t.Fatalf("missing injected CSS in HTML: %s", patched)
	}
	if strings.Contains(patched, `id="dsh-wake-fab"`) {
		t.Fatalf("unexpected floating button in HTML: %s", patched)
	}
}
