package quantum_engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Config configures the runtime behavior of Quantum Engine.
type Config struct {
	// Concurrency corresponds to the classic -c flag.
	// Sets the maximum number of concurrent active tmux sessions running simultaneously.
	// Default: 0 = unlimited (all tasks spawn concurrently).
	Concurrency int

	// PerTaskTimeout is the maximum duration allowed for a single task session before it is killed.
	// Default: 0 = no timeout.
	PerTaskTimeout time.Duration

	// WorkDir is the base directory for storing temporary worker output files and chunk scripts.
	// Default: os.TempDir()/quantum_<runID>
	WorkDir string

	// MergedOutputFile is the file path where all collected results are aggregated in real-time.
	// If empty, no merged file is written.
	MergedOutputFile string

	// Deduplicate controls whether identical output lines should be filtered out globally.
	// Default: true
	Deduplicate bool

	// EnableUI controls whether the live interactive ANSI terminal dashboard is drawn.
	// Default: true
	EnableUI bool

	// Title is the header title shown in the terminal UI dashboard.
	Title string

	// HitsLabel is the metric label shown in the UI (e.g. "Subdomains", "Open Ports", "Cracked Hashes").
	HitsLabel string

	// PollInterval defines how frequently the engine checks session health and collects new output lines.
	// Default: 200ms
	PollInterval time.Duration

	// KeepTempFiles determines if worker output files are preserved after the run finishes.
	// Default: false (automatically cleaned up)
	KeepTempFiles bool

	// OnResult is a user callback fired immediately whenever any worker discovers a new result line.
	OnResult func(line string, task Task)

	// OnTaskComplete is a user callback fired whenever an individual task completes.
	OnTaskComplete func(result TaskResult)
}

// DefaultConfig provides recommended production defaults.
func DefaultConfig() Config {
	return Config{
		Concurrency:    0, // Unlimited
		PerTaskTimeout: 0,
		Deduplicate:    true,
		EnableUI:       true,
		Title:          "QUANTUM ENGINE | PARALLEL ORCHESTRATOR",
		HitsLabel:      "Hits Found",
		PollInterval:   200 * time.Millisecond,
		KeepTempFiles:  false,
	}
}

// RunSummary contains the complete aggregated metrics and results of an Engine run.
type RunSummary struct {
	TotalTasks     int
	CompletedTasks int
	FailedTasks    int
	TotalHits      int
	Duration       time.Duration
	MergedOutput   string
}

// Engine is the central parallel orchestrator.
type Engine struct {
	config    Config
	runID     string
	tasks     []Task
	tasksMu   sync.Mutex
	collector *ResultCollector

	// Internal state tracking
	activeSessions   map[string]*activeSessionInfo
	activeSessionsMu sync.Mutex
	doneCount        int
	failedCount      int
	stateMu          sync.Mutex
	startTime        time.Time
}

type activeSessionInfo struct {
	task        Task
	sessionName string
	startTime   time.Time
}

// New creates and initializes a new Quantum Engine instance.
func New(cfg Config) (*Engine, error) {
	if err := CheckTmuxInstalled(); err != nil {
		return nil, err
	}

	runID := randomHex(3)

	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 200 * time.Millisecond
	}

	if cfg.WorkDir == "" {
		cfg.WorkDir = filepath.Join(os.TempDir(), fmt.Sprintf("quantum_%s", runID))
	}

	if err := os.MkdirAll(cfg.WorkDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create work dir %s: %w", cfg.WorkDir, err)
	}

	collector, err := NewResultCollector(cfg.MergedOutputFile, cfg.Deduplicate, cfg.OnResult)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize result collector: %w", err)
	}

	return &Engine{
		config:         cfg,
		runID:          runID,
		collector:      collector,
		activeSessions: make(map[string]*activeSessionInfo),
	}, nil
}

// AddTask queues a single task to be executed.
func (e *Engine) AddTask(t Task) {
	e.tasksMu.Lock()
	defer e.tasksMu.Unlock()

	// Ensure output file exists or is allocated
	if t.OutputFile == "" {
		t.OutputFile = filepath.Join(e.config.WorkDir, fmt.Sprintf("worker_%s_%s.out", t.ID, randomHex(2)))
	}

	e.tasks = append(e.tasks, t)
}

// AddTasks queues multiple tasks to be executed.
func (e *Engine) AddTasks(tasks []Task) {
	for _, t := range tasks {
		e.AddTask(t)
	}
}

// Run executes all queued tasks in parallel tmux sessions adhering to the Concurrency (-c) limit.
// It continuously collects results, updates the interactive UI, monitors timeouts, and performs cleanup.
func (e *Engine) Run(ctx context.Context) (*RunSummary, error) {
	e.startTime = time.Now()
	totalTasks := len(e.tasks)

	if totalTasks == 0 {
		return &RunSummary{Duration: 0}, nil
	}

	if e.config.EnableUI {
		HideCursor()
		defer ShowCursor()
	}

	// Semaphore channel for concurrency control (-c flag)
	// If Concurrency <= 0, buffer is sized to totalTasks (unlimited)
	limit := e.config.Concurrency
	if limit <= 0 || limit > totalTasks {
		limit = totalTasks
	}
	sem := make(chan struct{}, limit)

	// Channel to signal task queue dispatch
	taskQueue := make(chan Task, totalTasks)
	for _, t := range e.tasks {
		taskQueue <- t
	}
	close(taskQueue)

	var wg sync.WaitGroup

	// Background worker dispatcher
	go func() {
		for task := range taskQueue {
			select {
			case <-ctx.Done():
				return
			case sem <- struct{}{}: // Acquire concurrency slot
			}

			wg.Add(1)
			go func(t Task) {
				defer func() {
					<-sem // Release concurrency slot
					wg.Done()
				}()

				e.executeTaskSession(ctx, t)
			}(task)
		}
	}()

	// Polling & UI ticker loop
	ticker := time.NewTicker(e.config.PollInterval)
	defer ticker.Stop()

	doneWaitChan := make(chan struct{})
	go func() {
		wg.Wait()
		close(doneWaitChan)
	}()

engineLoop:
	for {
		select {
		case <-ctx.Done():
			KillAllActiveTmuxSessions()
			break engineLoop

		case <-doneWaitChan:
			// Final collection of all files
			e.pollAllFiles()
			break engineLoop

		case <-ticker.C:
			// 1. Collect lines from all task output files
			e.pollAllFiles()

			// 2. Check for task timeouts
			e.checkTimeouts()

			// 3. Render dashboard
			if e.config.EnableUI {
				e.renderUI()
			}
		}
	}

	// Final render to 100%
	if e.config.EnableUI {
		e.renderUI()
		fmt.Println() // Move cursor down after finishing UI
	}

	// Close collector and finalize
	_ = e.collector.Close()

	// Clean up temporary work directory unless KeepTempFiles is true
	if !e.config.KeepTempFiles {
		_ = os.RemoveAll(e.config.WorkDir)
	}

	e.stateMu.Lock()
	done := e.doneCount
	failed := e.failedCount
	e.stateMu.Unlock()

	return &RunSummary{
		TotalTasks:     totalTasks,
		CompletedTasks: done,
		FailedTasks:    failed,
		TotalHits:      e.collector.TotalHits(),
		Duration:       time.Since(e.startTime),
		MergedOutput:   e.config.MergedOutputFile,
	}, nil
}

func (e *Engine) executeTaskSession(ctx context.Context, t Task) {
	sessionName := GenerateSessionName(t.ID, e.runID)

	taskStart := time.Now()
	e.activeSessionsMu.Lock()
	e.activeSessions[sessionName] = &activeSessionInfo{
		task:        t,
		sessionName: sessionName,
		startTime:   taskStart,
	}
	e.activeSessionsMu.Unlock()

	defer func() {
		e.activeSessionsMu.Lock()
		delete(e.activeSessions, sessionName)
		e.activeSessionsMu.Unlock()
	}()

	// Spawn tmux session
	err := StartTmuxSession(sessionName, t.Command)
	if err != nil {
		e.stateMu.Lock()
		e.failedCount++
		e.doneCount++
		e.stateMu.Unlock()

		if e.config.OnTaskComplete != nil {
			e.config.OnTaskComplete(TaskResult{
				TaskID:     t.ID,
				ExitCode:   1,
				OutputFile: t.OutputFile,
				Duration:   time.Since(taskStart),
				Error:      err,
				Metadata:   t.Metadata,
			})
		}
		return
	}

	// Wait for session to finish or context cancellation
	sessionTicker := time.NewTicker(100 * time.Millisecond)
	defer sessionTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			KillTmuxSession(sessionName)
			return
		case <-sessionTicker.C:
			if !IsTmuxSessionAlive(sessionName) {
				// Task finished naturally
				KillTmuxSession(sessionName) // Ensure cleanup

				e.stateMu.Lock()
				e.doneCount++
				e.stateMu.Unlock()

				if e.config.OnTaskComplete != nil {
					e.config.OnTaskComplete(TaskResult{
						TaskID:     t.ID,
						ExitCode:   0,
						OutputFile: t.OutputFile,
						Duration:   time.Since(taskStart),
						Metadata:   t.Metadata,
					})
				}
				return
			}
		}
	}
}

func (e *Engine) pollAllFiles() {
	e.tasksMu.Lock()
	tasksCopy := make([]Task, len(e.tasks))
	copy(tasksCopy, e.tasks)
	e.tasksMu.Unlock()

	for _, task := range tasksCopy {
		_, _ = e.collector.CollectNewLines(task)
	}
}

func (e *Engine) checkTimeouts() {
	if e.config.PerTaskTimeout <= 0 {
		return
	}

	e.activeSessionsMu.Lock()
	defer e.activeSessionsMu.Unlock()

	now := time.Now()
	for sessionName, info := range e.activeSessions {
		if now.Sub(info.startTime) > e.config.PerTaskTimeout {
			// Kill timed out session
			KillTmuxSession(sessionName)
			delete(e.activeSessions, sessionName)

			e.stateMu.Lock()
			e.failedCount++
			e.doneCount++
			e.stateMu.Unlock()
		}
	}
}

func (e *Engine) renderUI() {
	e.activeSessionsMu.Lock()
	activeCount := len(e.activeSessions)
	e.activeSessionsMu.Unlock()

	e.stateMu.Lock()
	done := e.doneCount
	e.stateMu.Unlock()

	total := len(e.tasks)

	RenderUIDashboard(UIState{
		Title:          e.config.Title,
		ActiveSessions: activeCount,
		MaxConcurrency: e.config.Concurrency,
		DoneTasks:      done,
		TotalTasks:     total,
		TotalHits:      e.collector.TotalHits(),
		HitsLabel:      e.config.HitsLabel,
		StartTime:      e.startTime,
	})
}
