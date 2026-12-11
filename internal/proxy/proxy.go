package proxy

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"dsh-wake/internal/config"
	"dsh-wake/internal/manager"
	"dsh-wake/internal/native"
	"dsh-wake/internal/web"
)

const (
	wakeSessionCookieName = "dsh_wake_sid"
	cspFrameAncestors     = "frame-ancestors 'self' moz-extension:;"
)

type Handler struct {
	mgr             *manager.Manager
	sidebarCSS      string
	tokenFn         func() string
	sessionMu       sync.RWMutex
	sessionIDs      map[string]struct{}
	sidebarUnlocked bool
	indexHTML       []byte
}

func NewHandler(mgr *manager.Manager, tokenFn func() string) *Handler {
	if tokenFn == nil {
		tokenFn = native.ReadBridgeToken
	}
	indexHTML, _ := web.Assets.ReadFile("index.html")
	return &Handler{
		mgr:        mgr,
		sidebarCSS: web.ReadSidebarCSS(),
		tokenFn:    tokenFn,
		sessionIDs: make(map[string]struct{}),
		indexHTML:  indexHTML,
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (h *Handler) mintSession() string {
	sid := randomHex(24)
	h.sessionMu.Lock()
	h.sessionIDs[sid] = struct{}{}
	h.sidebarUnlocked = true
	h.sessionMu.Unlock()
	return sid
}

func (h *Handler) isSidebarUnlocked() bool {
	h.sessionMu.RLock()
	ok := h.sidebarUnlocked
	h.sessionMu.RUnlock()
	return ok
}

func (h *Handler) hasValidSession(r *http.Request) bool {
	c, err := r.Cookie(wakeSessionCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	h.sessionMu.RLock()
	_, ok := h.sessionIDs[c.Value]
	h.sessionMu.RUnlock()
	return ok
}

func constantTimeTokenMatch(actual string, expected string) bool {
	if expected == "" || actual == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) == 1
}

func isAllowedHost(host string, listenAddr string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	listenAddr = strings.ToLower(strings.TrimSpace(listenAddr))
	if host == listenAddr {
		return true
	}
	// Also allow localhost:<port> if port matches listenAddr port.
	if _, port, ok := strings.Cut(listenAddr, ":"); ok && host == "localhost:"+port {
		return true
	}
	return false
}

func isAllowedOrigin(origin string, listenAddr string, allowExtension bool) bool {
	if origin == "" {
		return true
	}
	if allowExtension && strings.HasPrefix(origin, "moz-extension://") {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && isAllowedHost(u.Host, listenAddr)
}

func setFrameHeaders(hdr http.Header) {
	hdr.Del("X-Frame-Options")
	hdr.Set("Content-Security-Policy", cspFrameAncestors)
}

func applyCORS(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if strings.HasPrefix(origin, "moz-extension://") {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Wake-Token")
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	cfg := h.mgr.Config()
	if !isAllowedHost(r.Host, cfg.ListenAddr) {
		http.Error(w, "forbidden host", http.StatusForbidden)
		return
	}

	isWakeAPI := strings.HasPrefix(r.URL.Path, "/_wake/api/")
	if r.Method == http.MethodOptions && isWakeAPI {
		if !isAllowedOrigin(r.Header.Get("Origin"), cfg.ListenAddr, true) {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		applyCORS(w, r)
		w.WriteHeader(http.StatusNoContent)
		return
	}

	if !isAllowedOrigin(r.Header.Get("Origin"), cfg.ListenAddr, isWakeAPI) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}

	if strings.HasPrefix(r.URL.Path, "/_wake") {
		h.serveWake(w, r)
		return
	}

	state, upstreamPort, _, upstreamCookie := h.mgr.UpstreamInfo()
	if state != manager.StateRunning || upstreamPort == 0 {
		if cfg.AutoWakeOnVisit && state == manager.StateStopped && r.URL.Path == "/" {
			_ = h.mgr.Start()
		}
		h.serveWakeHTML(w)
		return
	}

	h.proxyToUpstream(w, r, cfg.ListenAddr, upstreamPort, upstreamCookie)
}

func (h *Handler) serveWakeHTML(w http.ResponseWriter) {
	setFrameHeaders(w.Header())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(h.indexHTML)
}

func (h *Handler) serveWake(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/_wake", "/_wake/":
		h.serveWakeHTML(w)
		return

	case "/_wake/enter":
		tok := r.URL.Query().Get("token")
		if !constantTimeTokenMatch(tok, h.tokenFn()) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		sid := h.mintSession()
		http.SetCookie(w, &http.Cookie{
			Name:     wakeSessionCookieName,
			Value:    sid,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   false,
		})
		setFrameHeaders(w.Header())
		w.Header().Set("Cache-Control", "no-store")
		state, _, _, _ := h.mgr.UpstreamInfo()
		target := "/_wake"
		if state == manager.StateRunning {
			target = "/"
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return

	case "/_wake/api/status":
		applyCORS(w, r)
		setFrameHeaders(w.Header())
		writeJSON(w, http.StatusOK, h.mgr.Status())
		return

	case "/_wake/api/logs":
		applyCORS(w, r)
		setFrameHeaders(w.Header())
		writeJSON(w, http.StatusOK, map[string]any{"lines": h.mgr.Logs()})
		return

	case "/_wake/api/start":
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !h.authorizeWakeMutation(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		applyCORS(w, r)
		setFrameHeaders(w.Header())
		if err := h.mgr.Start(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, h.mgr.Status())
		return

	case "/_wake/api/stop":
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !h.authorizeWakeMutation(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		applyCORS(w, r)
		setFrameHeaders(w.Header())
		if err := h.mgr.Stop("manual_stop"); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, h.mgr.Status())
		return

	case "/_wake/api/config":
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !h.authorizeWakeMutation(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		applyCORS(w, r)
		setFrameHeaders(w.Header())
		var body struct {
			IdleNoClientSeconds *int  `json:"idleNoClientSeconds"`
			IdleInactiveSeconds *int  `json:"idleInactiveSeconds"`
			AutoCloseDisabled   *bool `json:"autoCloseDisabled"`
			AutoWakeOnVisit     *bool `json:"autoWakeOnVisit"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		err := h.mgr.UpdateConfig(func(c *config.Config) {
			if body.IdleNoClientSeconds != nil {
				c.IdleNoClientSeconds = *body.IdleNoClientSeconds
			}
			if body.IdleInactiveSeconds != nil {
				c.IdleInactiveSeconds = *body.IdleInactiveSeconds
			}
			if body.AutoCloseDisabled != nil {
				c.AutoCloseDisabled = *body.AutoCloseDisabled
			}
			if body.AutoWakeOnVisit != nil {
				c.AutoWakeOnVisit = *body.AutoWakeOnVisit
			}
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, h.mgr.Status())
		return

	default:
		http.NotFound(w, r)
	}
}

func (h *Handler) authorizeWakeMutation(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if strings.HasPrefix(origin, "moz-extension://") {
		return constantTimeTokenMatch(r.Header.Get("X-Wake-Token"), h.tokenFn())
	}
	// Same-origin requests from /_wake page inside 127.0.0.1:43180 are allowed when Sec-Fetch-Site is not cross-site,
	// or if X-Wake-Token matches.
	if constantTimeTokenMatch(r.Header.Get("X-Wake-Token"), h.tokenFn()) {
		return true
	}
	return r.Header.Get("Sec-Fetch-Site") != "cross-site"
}

func (h *Handler) proxyToUpstream(w http.ResponseWriter, r *http.Request, listenAddr string, upstreamPort int, upstreamCookie string) {
	isMutation := r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch || r.Method == http.MethodDelete
	isWS := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	h.mgr.ConnOpened()
	defer h.mgr.ConnClosed()
	h.mgr.RecordActivity(isMutation || isWS)

	target := &url.URL{
		Scheme: "http",
		Host:   "127.0.0.1:" + strconv.Itoa(upstreamPort),
	}

	injectHTML := r.Method == http.MethodGet && (r.URL.Path == "/" || r.URL.Path == "/index.html")
	sessionOK := h.hasValidSession(r) || (h.isSidebarUnlocked() && isTrustedSidebarFrameRequest(r, listenAddr))

	rp := &httputil.ReverseProxy{
		FlushInterval: -1,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			// Preserve exact Host so upstream dsh-client-connection isSameAuthorityOrigin(origin, host) succeeds!
			pr.Out.Host = listenAddr

			if sessionOK {
				if pr.Out.Header.Get("Sec-Fetch-Site") == "cross-site" {
					pr.Out.Header.Set("Sec-Fetch-Site", "same-origin")
				}
				if upstreamCookie != "" && !strings.Contains(pr.Out.Header.Get("Cookie"), "dsh-auth-") {
					existing := pr.Out.Header.Get("Cookie")
					if existing != "" {
						pr.Out.Header.Set("Cookie", existing+"; "+upstreamCookie)
					} else {
						pr.Out.Header.Set("Cookie", upstreamCookie)
					}
				}
			}

			if injectHTML {
				pr.Out.Header.Set("Accept-Encoding", "identity")
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			setFrameHeaders(resp.Header)
			if injectHTML && strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") {
				body, err := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if err != nil {
					return err
				}
				patched := injectSidebarAssets(body, h.sidebarCSS)
				resp.Body = io.NopCloser(bytes.NewReader(patched))
				resp.ContentLength = int64(len(patched))
				resp.Header.Set("Content-Length", strconv.Itoa(len(patched)))
				resp.Header.Del("Content-Encoding")
			}
			return nil
		},
	}

	tw := &trackingResponseWriter{
		ResponseWriter: w,
		onActivity: func(n int) {
			if n > 64 {
				h.mgr.RecordActivity(true)
			} else {
				h.mgr.RecordActivity(false)
			}
		},
	}
	rp.ServeHTTP(tw, r)
}

func isTrustedSidebarFrameRequest(r *http.Request, listenAddr string) bool {
	origin := r.Header.Get("Origin")
	if origin != "" {
		return isAllowedOrigin(origin, listenAddr, false)
	}
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Dest"), "iframe") {
		return true
	}
	ref := r.Header.Get("Referer")
	if ref != "" {
		if u, err := url.Parse(ref); err == nil && isAllowedHost(u.Host, listenAddr) {
			return true
		}
	}
	return r.Header.Get("Sec-Fetch-Site") != "cross-site"
}

func injectSidebarAssets(html []byte, css string) []byte {
	if len(html) == 0 || css == "" || bytes.Contains(html, []byte(`id="dsh-sidebar-polish"`)) {
		return html
	}
	styleTag := []byte(fmt.Sprintf("\n<style id=\"dsh-sidebar-polish\">\n%s\n</style>\n", css))

	if idx := bytes.Index(html, []byte("</head>")); idx >= 0 {
		var buf bytes.Buffer
		buf.Grow(len(html) + len(styleTag))
		buf.Write(html[:idx])
		buf.Write(styleTag)
		buf.Write(html[idx:])
		return buf.Bytes()
	}
	return html
}

type trackingResponseWriter struct {
	http.ResponseWriter
	onActivity func(int)
}

func (w *trackingResponseWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	if n > 0 && w.onActivity != nil {
		w.onActivity(n)
	}
	return n, err
}

func (w *trackingResponseWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *trackingResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
