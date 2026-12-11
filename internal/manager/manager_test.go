package manager

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"dsh-wake/internal/config"
	"dsh-wake/internal/proc"
)

type fakeRunner struct{}

func (fakeRunner) StartDSH(_ context.Context, _ string, _ int, _ string, _ func(string)) (*proc.Job, *exec.Cmd, error) {
	return nil, nil, nil
}

func TestIdleRulesAndActiveStreamReset(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	var stopReason string
	cfg := config.Config{
		ListenAddr:          "127.0.0.1:43180",
		Profile:             "wake",
		IdleNoClientSeconds: 180,
		IdleInactiveSeconds: 900,
	}
	m, err := New(cfg, "", fakeRunner{}, func(reason string) {
		stopReason = reason
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	m.nowFn = func() time.Time { return now }
	m.state = StateRunning
	m.lastSeen = now
	m.lastInteraction = now

	// Advance 100s with 0 connections -> still running (< 180s)
	now = now.Add(100 * time.Second)
	if m.CheckIdleOnce() {
		t.Fatalf("should not stop at 100s")
	}

	// Open a client connection and advance 500s -> Rule 1 does not trigger, Rule 2 (< 900s) does not trigger
	m.ConnOpened()
	now = now.Add(500 * time.Second)
	if m.CheckIdleOnce() {
		t.Fatalf("should not stop with active connection at 600s (< 900s)")
	}

	// User interaction resets 900s timer
	m.RecordActivity(true)
	now = now.Add(500 * time.Second)
	if m.CheckIdleOnce() {
		t.Fatalf("interaction should have reset inactive timer")
	}

	// Advance another 450s (total 950s since interaction) -> Rule 2 triggers idle_timeout
	now = now.Add(450 * time.Second)
	if !m.CheckIdleOnce() {
		t.Fatalf("expected idle_timeout stop")
	}
	if stopReason != "idle_timeout" {
		t.Fatalf("expected idle_timeout, got %q", stopReason)
	}
	if m.Status().State != StateStopped {
		t.Fatalf("expected StateStopped, got %s", m.Status().State)
	}
}

func TestIdleNoClientsTriggersStop(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	var stopReason string
	cfg := config.Config{
		ListenAddr:          "127.0.0.1:43180",
		Profile:             "wake",
		IdleNoClientSeconds: 60,
		IdleInactiveSeconds: 900,
	}
	m, err := New(cfg, "", fakeRunner{}, func(reason string) {
		stopReason = reason
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	m.nowFn = func() time.Time { return now }
	m.state = StateRunning
	m.lastSeen = now
	m.lastInteraction = now

	now = now.Add(61 * time.Second)
	if !m.CheckIdleOnce() {
		t.Fatalf("expected idle_no_clients stop")
	}
	if stopReason != "idle_no_clients" {
		t.Fatalf("expected idle_no_clients, got %q", stopReason)
	}
}

func TestAutoCloseDisabledPreventsIdleStop(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	cfg := config.Config{
		ListenAddr:          "127.0.0.1:43180",
		Profile:             "wake",
		IdleNoClientSeconds: 10,
		IdleInactiveSeconds: 10,
		AutoCloseDisabled:   true,
	}
	m, err := New(cfg, "", fakeRunner{}, nil)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	m.nowFn = func() time.Time { return now }
	m.state = StateRunning
	m.lastSeen = now
	m.lastInteraction = now

	now = now.Add(1 * time.Hour)
	if m.CheckIdleOnce() {
		t.Fatalf("expected AutoCloseDisabled to prevent idle stop")
	}
	if m.Status().IdleRemainingSeconds != -1 {
		t.Fatalf("expected -1 remaining when AutoCloseDisabled, got %d", m.Status().IdleRemainingSeconds)
	}
}
