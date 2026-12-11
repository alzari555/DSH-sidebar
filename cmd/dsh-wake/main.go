// Package main implements the dsh-wake native messaging host and standalone
// HTTP proxy. It builds on Windows, macOS, and Linux; the platform-specific
// pieces live in internal/native (registration) and internal/proc (process
// control and memory measurement).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"dsh-wake/internal/config"
	"dsh-wake/internal/manager"
	"dsh-wake/internal/native"
	"dsh-wake/internal/proxy"
)

func openLogFile() (*os.File, *log.Logger) {
	dshHome, err := config.DshHomeDir()
	if err != nil {
		return nil, log.New(io.Discard, "", 0)
	}
	_ = os.MkdirAll(dshHome, 0o755)
	logPath := filepath.Join(dshHome, "dsh-wake.log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, log.New(io.Discard, "", 0)
	}
	return f, log.New(f, "[dsh-wake] ", log.LstdFlags)
}

func main() {
	var (
		serveFlag      = flag.Bool("serve", false, "run standalone HTTP proxy and DSH process manager")
		autoStartFlag  = flag.Bool("auto-start", false, "start DSH immediately in --serve mode")
		exitOnIdleFlag = flag.Bool("exit-on-idle", true, "exit dsh-wake completely when DSH stops")
		nativeHostFlag = flag.Bool("native-host", false, "run persistent Firefox Native Messaging stdio host")
		registerFlag   = flag.Bool("register-native-host", false, "register the Firefox Native Messaging host for this OS user")
		unregisterFlag = flag.Bool("unregister-native-host", false, "unregister the Firefox Native Messaging host for this OS user")
		addrFlag       = flag.String("addr", "", "override listen address (default 127.0.0.1:43180)")
		profileFlag    = flag.String("profile", "", "override DSH profile (default wake)")
	)
	flag.Parse()

	exePath, err := os.Executable()
	if err != nil {
		exePath = os.Args[0]
	}

	if *registerFlag {
		manifestPath, regErr := native.Register(exePath)
		if regErr != nil {
			fmt.Fprintf(os.Stderr, "error registering native host: %v\n", regErr)
			os.Exit(1)
		}
		fmt.Printf("Registered native host '%s' -> %s\n", native.HostName, manifestPath)
		return
	}

	if *unregisterFlag {
		if unregErr := native.Unregister(); unregErr != nil {
			fmt.Fprintf(os.Stderr, "error unregistering native host: %v\n", unregErr)
			os.Exit(1)
		}
		fmt.Printf("Unregistered native host '%s'\n", native.HostName)
		return
	}

	cfgPath, err := config.DefaultPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config path error: %v\n", err)
		os.Exit(1)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config load error: %v\n", err)
		os.Exit(1)
	}
	if *addrFlag != "" {
		cfg.ListenAddr = *addrFlag
	}
	if *profileFlag != "" {
		cfg.Profile = *profileFlag
	}

	logFile, logger := openLogFile()
	if logFile != nil {
		defer logFile.Close()
	}

	if *serveFlag {
		runStandaloneServer(cfg, cfgPath, *autoStartFlag, *exitOnIdleFlag, logger)
		return
	}

	if *nativeHostFlag || !*serveFlag {
		runNativeHostLoop(cfg, cfgPath, *exitOnIdleFlag, logger)
	}
}

func runNativeHostLoop(cfg config.Config, cfgPath string, exitOnIdle bool, logger *log.Logger) {
	logger.Printf("starting persistent native host loop (args=%v)", os.Args)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	var (
		mu        sync.Mutex
		stdoutMu  sync.Mutex
		srv       *http.Server
		mgr       *manager.Manager
		ownsLocal bool
	)

	writeReply := func(resp native.Response) {
		stdoutMu.Lock()
		defer stdoutMu.Unlock()
		if err := native.WriteFrame(os.Stdout, resp); err != nil {
			logger.Printf("WriteFrame error: %v", err)
		}
	}

	shutdownAll := func(reason string) {
		logger.Printf("shutting down native host (%s)", reason)
		native.ClearActivePage()
		mu.Lock()
		localMgr := mgr
		localSrv := srv
		mu.Unlock()
		if localMgr != nil {
			_ = localMgr.Stop(reason)
		}
		if localSrv != nil {
			sCtx, sCancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = localSrv.Shutdown(sCtx)
			sCancel()
		}
		cancel()
	}

	ensureLocalServer := func() (*manager.Manager, error) {
		mu.Lock()
		if mgr != nil {
			m := mgr
			mu.Unlock()
			return m, nil
		}
		mu.Unlock()

		ln, err := net.Listen("tcp", cfg.ListenAddr)
		if err != nil {
			return nil, err
		}

		var m *manager.Manager
		onStop := func(reason string) {
			logger.Printf("manager stopped (%s), exitOnIdle=%v", reason, exitOnIdle)
			if !exitOnIdle {
				return
			}
			go func() {
				time.Sleep(300 * time.Millisecond)
				mu.Lock()
				localSrv := srv
				mu.Unlock()
				if localSrv != nil {
					sCtx, sCancel := context.WithTimeout(context.Background(), 2*time.Second)
					_ = localSrv.Shutdown(sCtx)
					sCancel()
				}
				cancel()
			}()
		}

		m, err = manager.New(cfg, cfgPath, nil, onStop)
		if err != nil {
			_ = ln.Close()
			return nil, err
		}
		handler := proxy.NewHandler(m, nil)
		s := &http.Server{
			Addr:    cfg.ListenAddr,
			Handler: handler,
		}

		mu.Lock()
		mgr = m
		srv = s
		ownsLocal = true
		mu.Unlock()

		go m.RunIdleLoop(ctx)
		go func() {
			logger.Printf("HTTP proxy listening on http://%s", cfg.ListenAddr)
			if err := s.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logger.Printf("http serve error: %v", err)
			}
		}()

		return m, nil
	}

	baseURL := "http://" + cfg.ListenAddr

	go func() {
		for {
			payload, err := native.ReadFrame(os.Stdin)
			if err != nil {
				logger.Printf("stdin closed/error: %v", err)
				shutdownAll("native_port_closed")
				return
			}
			var req native.Request
			if err := json.Unmarshal(payload, &req); err != nil {
				writeReply(native.Response{OK: false, Error: "invalid JSON request"})
				continue
			}
			logger.Printf("received native action=%q", req.Action)

			switch req.Action {
			case "", "status":
				mu.Lock()
				m := mgr
				mu.Unlock()
				if m != nil {
					st := m.Status()
					writeReply(native.Response{
						OK:          true,
						Running:     st.State == manager.StateRunning,
						State:       string(st.State),
						URL:         baseURL,
						BridgeToken: native.ReadBridgeToken(),
					})
				} else {
					state, ok := native.ProbeStatus(baseURL)
					writeReply(native.Response{
						OK:          true,
						Running:     ok && state == "running",
						State:       state,
						URL:         baseURL,
						BridgeToken: native.ReadBridgeToken(),
					})
				}

			case "start":
				m, err := ensureLocalServer()
				if err != nil {
					// Port may already be served by another dsh-wake instance; try HTTP fallback.
					if state, ok := native.ProbeStatus(baseURL); ok {
						tok := native.ReadBridgeToken()
						if state == "stopped" {
							_ = native.PostWake(baseURL+"/_wake/api/start", tok)
						}
						writeReply(native.Response{
							OK:          true,
							Running:     state == "running",
							State:       state,
							URL:         baseURL,
							BridgeToken: tok,
						})
						continue
					}
					logger.Printf("ensureLocalServer failed: %v", err)
					writeReply(native.Response{OK: false, Error: err.Error()})
					continue
				}
				if err := m.Start(); err != nil {
					logger.Printf("m.Start failed: %v", err)
					writeReply(native.Response{OK: false, Error: err.Error()})
					continue
				}
				st := m.Status()
				writeReply(native.Response{
					OK:          true,
					Running:     st.State == manager.StateRunning,
					State:       string(st.State),
					URL:         baseURL,
					BridgeToken: native.ReadBridgeToken(),
				})

			case "stop":
				native.ClearActivePage()
				mu.Lock()
				local := ownsLocal
				m := mgr
				mu.Unlock()
				if !local {
					_ = native.PostWake(baseURL+"/_wake/api/stop", native.ReadBridgeToken())
				} else if m != nil {
					_ = m.Stop("manual_stop")
				}
				writeReply(native.Response{
					OK:          true,
					Running:     false,
					State:       "stopped",
					URL:         baseURL,
					BridgeToken: native.ReadBridgeToken(),
				})
				if exitOnIdle {
					go func() {
						time.Sleep(150 * time.Millisecond)
						shutdownAll("manual_stop")
					}()
				}

			case "page_context":
				if err := native.WriteActivePage(native.PageContext{
					Enabled:   req.Enabled,
					Title:     req.Title,
					URL:       req.URL,
					Selection: req.Selection,
					Text:      req.Text,
					UpdatedAt: req.UpdatedAt,
				}); err != nil {
					writeReply(native.Response{OK: false, Error: err.Error()})
					continue
				}
				writeReply(native.Response{OK: true})

			default:
				writeReply(native.Response{OK: false, Error: "unknown action: " + req.Action})
			}
		}
	}()

	<-ctx.Done()
	native.ClearActivePage()
	mu.Lock()
	localMgr := mgr
	localSrv := srv
	mu.Unlock()
	if localMgr != nil {
		_ = localMgr.Stop("context_done")
	}
	if localSrv != nil {
		sCtx, sCancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = localSrv.Shutdown(sCtx)
		sCancel()
	}
	logger.Printf("native host exited cleanly")
}

func runStandaloneServer(cfg config.Config, cfgPath string, autoStart bool, exitOnIdle bool, logger *log.Logger) {
	ln, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "listen %s failed: %v\n", cfg.ListenAddr, err)
		os.Exit(1)
	}

	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	var srv *http.Server
	var mgr *manager.Manager

	onStop := func(reason string) {
		logger.Printf("standalone manager stopped (%s)", reason)
		if !exitOnIdle {
			return
		}
		go func() {
			time.Sleep(300 * time.Millisecond)
			if srv != nil {
				shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_ = srv.Shutdown(shutdownCtx)
				cancel()
			}
			stopSignals()
		}()
	}

	mgr, err = manager.New(cfg, cfgPath, nil, onStop)
	if err != nil {
		fmt.Fprintf(os.Stderr, "manager init failed: %v\n", err)
		os.Exit(1)
	}

	handler := proxy.NewHandler(mgr, nil)
	srv = &http.Server{
		Addr:    cfg.ListenAddr,
		Handler: handler,
	}

	go mgr.RunIdleLoop(ctx)

	if autoStart {
		go func() {
			_ = mgr.Start()
		}()
	}

	go func() {
		<-ctx.Done()
		_ = mgr.Stop("server_shutdown")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = srv.Shutdown(shutdownCtx)
		cancel()
	}()

	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(os.Stderr, "http serve error: %v\n", err)
		os.Exit(1)
	}
}
