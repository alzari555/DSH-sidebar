//go:build !windows

package proc

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ConfigureCmd starts the child in its own process group so the whole tree
// can be signalled at once (the Unix counterpart of a Windows Job Object).
func ConfigureCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// KillTree force-terminates a process group (the child was started with Setpgid).
func KillTree(pid int) {
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	_ = syscall.Kill(pid, syscall.SIGKILL)
}

// AttachParentConsole is a no-op outside Windows.
func AttachParentConsole() {}

// Job groups the DSH process tree by process group id.
type Job struct {
	mu   sync.Mutex
	pgid int
}

func CreateKillOnCloseJob() (*Job, error) { return &Job{}, nil }

// AssignPID records the group led by pid (the child was started with Setpgid).
func (j *Job) AssignPID(pid int) error {
	if j == nil {
		return nil
	}
	if pid <= 0 {
		return fmt.Errorf("invalid pid %d", pid)
	}
	j.mu.Lock()
	j.pgid = pid
	j.mu.Unlock()
	return nil
}

// TerminateAndClose asks the group to exit, then force-kills what remains.
func (j *Job) TerminateAndClose() error {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	pgid := j.pgid
	j.pgid = 0
	j.mu.Unlock()
	if pgid <= 0 {
		return nil
	}
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(-pgid, 0); err != nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	return nil
}

func (j *Job) group() int {
	if j == nil {
		return 0
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.pgid
}

type psRow struct {
	pid, pgid int
	rssKB     float64
}

func psRows() []psRow {
	out, err := exec.Command("ps", "-axo", "pid=,pgid=,rss=").Output()
	if err != nil {
		return nil
	}
	var rows []psRow
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		pgid, e2 := strconv.Atoi(f[1])
		rss, e3 := strconv.ParseFloat(f[2], 64)
		if e1 != nil || e2 != nil || e3 != nil {
			continue
		}
		rows = append(rows, psRow{pid, pgid, rss})
	}
	return rows
}

func (j *Job) ProcessIDs() []int {
	pgid := j.group()
	if pgid == 0 {
		return nil
	}
	var pids []int
	for _, r := range psRows() {
		if r.pgid == pgid {
			pids = append(pids, r.pid)
		}
	}
	return pids
}

// WorkingSetMB sums resident memory of the process group and counts processes.
func (j *Job) WorkingSetMB() (float64, int) {
	pgid := j.group()
	if pgid == 0 {
		return 0, 0
	}
	var kb float64
	n := 0
	for _, r := range psRows() {
		if r.pgid == pgid {
			kb += r.rssKB
			n++
		}
	}
	return kb / 1024, n
}

// SelfWorkingSetMB reports the resident memory of this process.
func SelfWorkingSetMB() float64 {
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		return 0
	}
	kb, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0
	}
	return kb / 1024
}
