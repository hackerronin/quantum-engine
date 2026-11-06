package quantum_engine

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
)

var (
	// ErrTmuxNotInstalled is returned when tmux binary is not found in $PATH.
	ErrTmuxNotInstalled = errors.New("tmux is not installed or not in system PATH")

	// Global session registry to guarantee zero orphan tmux sessions upon exit
	globalSessionRegistry   = make(map[string]bool)
	globalSessionRegistryMu sync.Mutex
	signalHandlerOnce       sync.Once
)

// CheckTmuxInstalled verifies if tmux is installed and accessible.
func CheckTmuxInstalled() error {
	_, err := exec.LookPath("tmux")
	if err != nil {
		return ErrTmuxNotInstalled
	}
	return nil
}

// initSignalHandler sets up a graceful shutdown trap for SIGINT and SIGTERM.
// When triggered, it forcefully kills all tracked tmux sessions before exiting.
func initSignalHandler() {
	signalHandlerOnce.Do(func() {
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		go func() {
			<-sigChan
			// Kill all active sessions instantly
			KillAllActiveTmuxSessions()
			os.Exit(130)
		}()
	})
}

// GenerateSessionName creates a sanitized, collision-free tmux session name.
// Format: "qe_<prefix>_<taskID>_<randomHex>"
func GenerateSessionName(taskID string, runID string) string {
	cleanID := sanitizeString(taskID)
	if len(cleanID) > 20 {
		cleanID = cleanID[:20]
	}
	randomPart := randomHex(3) // 6 hex characters
	return fmt.Sprintf("qe_%s_%s_%s", runID, cleanID, randomPart)
}

func sanitizeString(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

func randomHex(n int) string {
	bytes := make([]byte, n)
	if _, err := rand.Read(bytes); err != nil {
		return "rnd"
	}
	return hex.EncodeToString(bytes)
}

// StartTmuxSession spawns a new detached tmux session running the specified shell command.
func StartTmuxSession(sessionName string, command string) error {
	initSignalHandler()

	// Register session before spawning
	registerTmuxSession(sessionName)

	// Command execution inside tmux
	// Using sh -c to ensure complex pipes, redirects, and environment variables are properly evaluated
	cmd := exec.Command("tmux", "new-session", "-d", "-s", sessionName, command)
	if err := cmd.Run(); err != nil {
		unregisterTmuxSession(sessionName)
		return fmt.Errorf("failed to spawn tmux session %s: %w", sessionName, err)
	}

	return nil
}

// IsTmuxSessionAlive checks whether the given tmux session is currently active.
func IsTmuxSessionAlive(sessionName string) bool {
	cmd := exec.Command("tmux", "has-session", "-t", sessionName)
	return cmd.Run() == nil
}

// KillTmuxSession terminates a specific tmux session and unregisters it.
func KillTmuxSession(sessionName string) {
	_ = exec.Command("tmux", "kill-session", "-t", sessionName).Run()
	unregisterTmuxSession(sessionName)
}

// KillAllActiveTmuxSessions terminates all known active sessions tracked by Quantum Engine.
func KillAllActiveTmuxSessions() {
	globalSessionRegistryMu.Lock()
	sessions := make([]string, 0, len(globalSessionRegistry))
	for s := range globalSessionRegistry {
		sessions = append(sessions, s)
	}
	globalSessionRegistryMu.Unlock()

	for _, s := range sessions {
		_ = exec.Command("tmux", "kill-session", "-t", s).Run()
	}

	globalSessionRegistryMu.Lock()
	globalSessionRegistry = make(map[string]bool)
	globalSessionRegistryMu.Unlock()
}

func registerTmuxSession(sessionName string) {
	globalSessionRegistryMu.Lock()
	defer globalSessionRegistryMu.Unlock()
	globalSessionRegistry[sessionName] = true
}

func unregisterTmuxSession(sessionName string) {
	globalSessionRegistryMu.Lock()
	defer globalSessionRegistryMu.Unlock()
	delete(globalSessionRegistry, sessionName)
}

// GetActiveSessionCount returns how many sessions are currently tracked.
func GetActiveSessionCount() int {
	globalSessionRegistryMu.Lock()
	defer globalSessionRegistryMu.Unlock()
	return len(globalSessionRegistry)
}
