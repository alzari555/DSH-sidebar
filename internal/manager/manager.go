package manager

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"dsh-wake/internal/config"
	"dsh-wake/internal/dshenv"
	"dsh-wake/internal/proc"
)

type State string

const (
	StateStopped  State = "stopped"
	StateStarting State = "starting"
	StateRunning  State = "running"
	StateStopping State = "stopping"
)

const maxLogLines = 300

var tokenURLRegex = regexp.MustCompile(`https?://[^/\s]+/\?token=([A-Za-z0-9._-]+)`)

type StatusSnapshot struct {
	State                State         `json:"state"`
	Profile              string        `json:"profile"`
	ListenAddr           string        `json:"listenAddr"`
	UpstreamPort         int           `json:"upstreamPort,omitempty"`
	WakeRAMMB            float64       `json:"wakeRamMb"`
	DSHRAMMB             float64       `json:"dshRamMb"`
	DSHProcesses         int           `json:"dshProcesses"`
	ActiveConnections    int64         `json:"activeConnections"`
	IdleRemainingSeconds int           `json:"idleRemainingSeconds"`
	LastError            string        `json:"lastError,omitempty"`
	LastStopReason       string        `json:"lastStopReason,omitempty"`
	Config               config.Config `json:"config"`
}

type Runner interface {
	StartDSH(ctx context.Context, profile string, port int, publicURL string, onLine func(string)) (*proc.Job, *exec.Cmd, error)
}

type defaultRunner struct {
	nodePath string
	dshBin   string
}

func FindNodeAndDSH() (string, string, error) {
	nodePath, err := dshenv.FindNode()
	if err != nil {
		return "", "", err
	}
	dshBin, err := dshenv.FindDSHBin()
	if err != nil {
		return "", "", err
	}
	return nodePath, dshBin, nil
}

func (r defaultRunner) StartDSH(_ context.Context, profile string, port int, publicURL string, onLine func(string)) (*proc.Job, *exec.Cmd, error) {
	job, jobErr := proc.CreateKillOnCloseJob()
	if jobErr != nil {
		onLine("[dsh-wake] warning: Job Object no disponible (" + jobErr.Error() + "), usando fallback de kill por arbol de procesos")
		job = nil
	}

	args := []string{
		r.dshBin,
		"--profile", profile,
		"--port", fmt.Sprintf("%d", port),
		"--no-open",
		"--public-url", publicURL,
	}
	cmd := exec.Command(r.nodePath, args...)
	cmd.Env = dshenv.WithToolPath(os.Environ(), r.nodePath)
	proc.ConfigureCmd(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		if job != nil {
			_ = job.TerminateAndClose()
		}
		return nil, nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		if job != nil {
			_ = job.TerminateAndClose()
		}
		return nil, nil, err
	}

	if err := cmd.Start(); err != nil {
		if job != nil {
			_ = job.TerminateAndClose()
		}
		return nil, nil, err
	}

	if job != nil {
		if err := job.AssignPID(cmd.Process.Pid); err != nil {
			onLine("[dsh-wake] warning: AssignPID falló (" + err.Error() + "), usando fallback de kill por arbol de procesos")
			_ = job.TerminateAndClose()
			job = nil
		}
	}

	go scanStream(stdout, onLine)
	go scanStream(stderr, onLine)

	return job, cmd, nil
}

func scanStream(r io.Reader, onLine func(string)) {
	scanner := bufio.NewScanner(r)
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 512*1024)
	for scanner.Scan() {
		onLine(scanner.Text())
	}
}

type Manager struct {
	mu              sync.Mutex
	cfg             config.Config
	cfgPath         string
	runner          Runner
	state           State
	job             *proc.Job
	cmd             *exec.Cmd
	pid             int
	upstreamPort    int
	launchToken     string
	upstreamCookie  string
	lastError       string
	lastStopReason  string
	logs            []string
	activeConns     int64
	lastSeen        time.Time
	lastInteraction time.Time
	nowFn           func() time.Time
	onStop          func(reason string)
	gen             uint64
}

func New(cfg config.Config, cfgPath string, runner Runner, onStop func(reason string)) (*Manager, error) {
	cfg.Normalize()
	if runner == nil {
		nodePath, dshBin, err := FindNodeAndDSH()
		if err != nil {
			return nil, err
		}
		runner = defaultRunner{nodePath: nodePath, dshBin: dshBin}
	}
	now := time.Now()
	return &Manager{
		cfg:             cfg,
		cfgPath:         cfgPath,
		runner:          runner,
		state:           StateStopped,
		lastSeen:        now,
		lastInteraction: now,
		nowFn:           time.Now,
		onStop:          onStop,
	}, nil
}

func reserveFreePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port, nil
}

func (m *Manager) appendLog(line string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs = append(m.logs, line)
	if len(m.logs) > maxLogLines {
		m.logs = append([]string(nil), m.logs[len(m.logs)-maxLogLines:]...)
	}
}

func (m *Manager) Logs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.logs))
	copy(out, m.logs)
	return out
}

func (m *Manager) Config() config.Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

func (m *Manager) UpdateConfig(fn func(*config.Config)) error {
	m.mu.Lock()
	cfg := m.cfg
	fn(&cfg)
	cfg.Normalize()
	m.cfg = cfg
	cfgPath := m.cfgPath
	m.mu.Unlock()
	if cfgPath != "" {
		return config.Save(cfgPath, cfg)
	}
	return nil
}

func (m *Manager) Start() error {
	m.mu.Lock()
	if m.state == StateRunning || m.state == StateStarting {
		m.mu.Unlock()
		return nil
	}
	if m.state == StateStopping {
		m.mu.Unlock()
		return fmt.Errorf("dsh se está apagando, reintentá en un segundo")
	}

	port, err := reserveFreePort()
	if err != nil {
		m.lastError = err.Error()
		m.mu.Unlock()
		return err
	}

	m.gen++
	gen := m.gen
	m.state = StateStarting
	m.upstreamPort = port
	m.launchToken = ""
	m.upstreamCookie = ""
	m.lastError = ""
	m.logs = nil
	now := m.nowFn()
	m.lastSeen = now
	m.lastInteraction = now
	profile := m.cfg.Profile
	publicURL := "http://" + m.cfg.ListenAddr
	listenAddr := m.cfg.ListenAddr
	m.mu.Unlock()

	job, cmd, err := m.runner.StartDSH(context.Background(), profile, port, publicURL, func(line string) {
		m.appendLog(line)
		if match := tokenURLRegex.FindStringSubmatch(line); len(match) == 2 {
			tok := match[1]
			go m.completeReady(gen, port, listenAddr, tok)
		}
	})
	if err != nil {
		m.mu.Lock()
		if m.gen == gen {
			m.state = StateStopped
			m.upstreamPort = 0
			m.lastError = err.Error()
		}
		m.mu.Unlock()
		return err
	}

	m.mu.Lock()
	if m.gen != gen {
		m.mu.Unlock()
		_ = job.TerminateAndClose()
		return nil
	}
	m.job = job
	m.cmd = cmd
	if cmd != nil && cmd.Process != nil {
		m.pid = cmd.Process.Pid
	}
	m.mu.Unlock()

	go m.waitProcess(gen, cmd)
	go m.watchStartupTimeout(gen, 60*time.Second)
	return nil
}

func (m *Manager) completeReady(gen uint64, port int, listenAddr string, launchToken string) {
	cookie, err := mintUpstreamCookie(port, listenAddr, launchToken)
	if err != nil {
		m.appendLog("[dsh-wake] warning: no se pudo capturar cookie inicial: " + err.Error())
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.gen != gen || m.state != StateStarting {
		return
	}
	m.launchToken = launchToken
	if cookie != "" {
		m.upstreamCookie = cookie
	}
	m.state = StateRunning
	now := m.nowFn()
	m.lastSeen = now
	m.lastInteraction = now
}

func mintUpstreamCookie(port int, listenAddr string, launchToken string) (string, error) {
	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	reqURL := fmt.Sprintf("http://127.0.0.1:%d/?token=%s", port, launchToken)
	req, err := http.NewRequest(http.MethodGet, reqURL, nil)
	if err != nil {
		return "", err
	}
	req.Host = listenAddr
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var pairs []string
	for _, c := range resp.Cookies() {
		if strings.HasPrefix(c.Name, "dsh-auth-") && c.Value != "" {
			pairs = append(pairs, c.Name+"="+c.Value)
		}
	}
	if len(pairs) == 0 {
		return "", fmt.Errorf("upstream status %d sin cookie dsh-auth", resp.StatusCode)
	}
	return strings.Join(pairs, "; "), nil
}

func (m *Manager) waitProcess(gen uint64, cmd *exec.Cmd) {
	err := cmd.Wait()
	m.mu.Lock()
	if m.gen != gen {
		m.mu.Unlock()
		return
	}
	wasRunningOrStarting := m.state == StateRunning || m.state == StateStarting
	if wasRunningOrStarting && err != nil {
		m.lastError = "dsh terminó inesperadamente: " + err.Error()
		m.lastStopReason = "process_exited"
	}
	job := m.job
	m.job = nil
	m.cmd = nil
	m.pid = 0
	m.state = StateStopped
	m.upstreamPort = 0
	m.launchToken = ""
	m.upstreamCookie = ""
	m.mu.Unlock()

	if job != nil {
		_ = job.TerminateAndClose()
	}
}

func (m *Manager) watchStartupTimeout(gen uint64, timeout time.Duration) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	<-timer.C

	m.mu.Lock()
	if m.gen != gen || m.state != StateStarting {
		m.mu.Unlock()
		return
	}
	m.lastError = "timeout esperando arranque de dsh"
	m.mu.Unlock()
	_ = m.Stop("startup_timeout")
}

func (m *Manager) Stop(reason string) error {
	m.mu.Lock()
	if m.state == StateStopped || m.state == StateStopping {
		m.mu.Unlock()
		return nil
	}
	m.gen++
	m.state = StateStopping
	m.lastStopReason = reason
	job := m.job
	pid := m.pid
	m.job = nil
	m.cmd = nil
	m.pid = 0
	m.upstreamPort = 0
	m.launchToken = ""
	m.upstreamCookie = ""
	onStop := m.onStop
	m.mu.Unlock()

	var err error
	if job != nil {
		err = job.TerminateAndClose()
	} else if pid > 0 {
		proc.KillTree(pid)
	}

	m.mu.Lock()
	m.state = StateStopped
	m.mu.Unlock()

	if onStop != nil {
		onStop(reason)
	}
	return err
}

func (m *Manager) UpstreamInfo() (State, int, string, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state, m.upstreamPort, m.launchToken, m.upstreamCookie
}

func (m *Manager) ConnOpened() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.activeConns++
	m.lastSeen = m.nowFn()
}

func (m *Manager) ConnClosed() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activeConns > 0 {
		m.activeConns--
	}
	m.lastSeen = m.nowFn()
}

func (m *Manager) RecordActivity(isInteraction bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.nowFn()
	m.lastSeen = now
	if isInteraction {
		m.lastInteraction = now
	}
}

func (m *Manager) idleReasonLocked(now time.Time) (string, int) {
	if m.state != StateRunning || m.cfg.AutoCloseDisabled {
		return "", -1
	}
	remaining := -1

	if m.cfg.IdleNoClientSeconds > 0 {
		if m.activeConns == 0 {
			elapsed := int(now.Sub(m.lastSeen).Seconds())
			rem := m.cfg.IdleNoClientSeconds - elapsed
			if rem <= 0 {
				return "idle_no_clients", 0
			}
			remaining = rem
		}
	}

	if m.cfg.IdleInactiveSeconds > 0 {
		elapsed := int(now.Sub(m.lastInteraction).Seconds())
		rem := m.cfg.IdleInactiveSeconds - elapsed
		if rem <= 0 {
			return "idle_timeout", 0
		}
		if remaining < 0 || rem < remaining {
			remaining = rem
		}
	}

	return "", remaining
}

func (m *Manager) CheckIdleOnce() bool {
	m.mu.Lock()
	if m.state == StateRunning && m.activeConns > 0 {
		m.lastSeen = m.nowFn()
	}
	reason, _ := m.idleReasonLocked(m.nowFn())
	m.mu.Unlock()

	if reason != "" {
		_ = m.Stop(reason)
		return true
	}
	return false
}

func (m *Manager) RunIdleLoop(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.CheckIdleOnce()
		}
	}
}

func (m *Manager) Status() StatusSnapshot {
	m.mu.Lock()
	job := m.job
	state := m.state
	profile := m.cfg.Profile
	listenAddr := m.cfg.ListenAddr
	upstreamPort := m.upstreamPort
	activeConns := m.activeConns
	lastError := m.lastError
	lastStopReason := m.lastStopReason
	cfg := m.cfg
	_, rem := m.idleReasonLocked(m.nowFn())
	m.mu.Unlock()

	var dshRAM float64
	var dshProcs int
	if state == StateRunning || state == StateStarting {
		if job != nil {
			dshRAM, dshProcs = job.WorkingSetMB()
		} else {
			dshProcs = 1
		}
	}

	return StatusSnapshot{
		State:                state,
		Profile:              profile,
		ListenAddr:           listenAddr,
		UpstreamPort:         upstreamPort,
		WakeRAMMB:            proc.SelfWorkingSetMB(),
		DSHRAMMB:             dshRAM,
		DSHProcesses:         dshProcs,
		ActiveConnections:    activeConns,
		IdleRemainingSeconds: rem,
		LastError:            lastError,
		LastStopReason:       lastStopReason,
		Config:               cfg,
	}
}
