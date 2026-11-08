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
	// Sets the maximum number of concurrent active background sessions running simultaneously.
	// Default: 0 = unlimited / 50.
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

	// Target is an optional target identifier displayed on the UI (e.g. "example.com" or "all.txt").
	Target string

	// HitsLabel is the metric label shown in the UI (e.g. "Unique Subdomains", "Open Ports", "Unique Domains").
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
		Concurrency:    0,
		PerTaskTimeout: 0,
		Deduplicate:    true,
		EnableUI:       true,
		Title:          "QUANTUM ENGINE | PARALLEL ORCHESTRATOR",
		HitsLabel:      "Discoveries",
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

	// Real-time velocity & speed metrics
	lastSpeedCalcTime time.Time
	lastSpeedHits     int
	lastSpeedTasks    int
	liveHitsSpeed     float64
	liveTasksSpeed    float64
	speedMu           sync.Mutex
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

// WorkDir returns the base directory used for temporary worker output files.
func (e *Engine) WorkDir() string {
	return e.config.WorkDir
}

// AllocWorkerOut generates an isolated temporary file path inside WorkDir for a task worker.
func (e *Engine) AllocWorkerOut(taskID string) string {
	return filepath.Join(e.config.WorkDir, fmt.Sprintf("w_%s_%s.out", sanitizeString(taskID), randomHex(2)))
}

// SetTitle updates the dashboard header title.
func (e *Engine) SetTitle(title string) {
	e.config.Title = title
}

// SetTarget updates the dashboard target string.
func (e *Engine) SetTarget(target string) {
	e.config.Target = target
}

// AddTask queues a single task to be executed.
func (e *Engine) AddTask(t Task) {
	e.tasksMu.Lock()
	defer e.tasksMu.Unlock()

	if t.OutputFile == "" {
		t.OutputFile = e.AllocWorkerOut(t.ID)
	}

	e.tasks = append(e.tasks, t)
}

// AddTasks queues multiple tasks to be executed.
func (e *Engine) AddTasks(tasks []Task) {
	for _, t := range tasks {
		e.AddTask(t)
	}
}

// Run executes all queued tasks previously added via AddTask/AddTasks.
func (e *Engine) Run(ctx context.Context) (*RunSummary, error) {
	e.tasksMu.Lock()
	total := len(e.tasks)
	taskChan := make(chan Task, total)
	for _, t := range e.tasks {
		taskChan <- t
	}
	close(taskChan)
	e.tasks = nil
	e.tasksMu.Unlock()

	return e.RunStream(ctx, taskChan, total)
}

// RunFileStream streams lines from a massive file on-the-fly, constructs tasks,
// and executes them in parallel tmux sessions with near-zero RAM footprint.
func (e *Engine) RunFileStream(ctx context.Context, filePath string, taskBuilder func(line string, idx int) Task) (*RunSummary, error) {
	totalLines, _ := FastCountLines(filePath)
	if totalLines <= 0 {
		totalLines = 1
	}

	lineChan, err := StreamFileLines(ctx, filePath, 256)
	if err != nil {
		return nil, err
	}

	taskChan := make(chan Task, 256)

	go func() {
		defer close(taskChan)
		idx := 1
		for {
			select {
			case <-ctx.Done():
				return
			case line, ok := <-lineChan:
				if !ok {
					return
				}
				task := taskBuilder(line, idx)
				idx++
				if task.OutputFile == "" {
					task.OutputFile = e.AllocWorkerOut(task.ID)
				}
				select {
				case <-ctx.Done():
					return
				case taskChan <- task:
				}
			}
		}
	}()

	return e.RunStream(ctx, taskChan, totalLines)
}

// RunBatchFileStream splits large files into temporary batch files on-the-fly and executes them.
func (e *Engine) RunBatchFileStream(ctx context.Context, filePath string, batchSize int, taskBuilder func(batch BatchChunk) Task) (*RunSummary, error) {
	batchDir := filepath.Join(e.config.WorkDir, "batches")
	batchChan, totalBatches, err := StreamFileBatches(ctx, filePath, batchSize, batchDir, 64)
	if err != nil {
		return nil, err
	}

	taskChan := make(chan Task, 64)

	go func() {
		defer close(taskChan)
		for {
			select {
			case <-ctx.Done():
				return
			case batch, ok := <-batchChan:
				if !ok {
					return
				}
				task := taskBuilder(batch)
				if task.OutputFile == "" {
					task.OutputFile = e.AllocWorkerOut(task.ID)
				}
				select {
				case <-ctx.Done():
					return
				case taskChan <- task:
				}
			}
		}
	}()

	return e.RunStream(ctx, taskChan, totalBatches)
}

// RunItemSourcesStream executes the SubX model:
// For each item (e.g. domain) in filePath, it launches all sources simultaneously in tmux,
// streams & deduplicates findings, immediately removes temp files, and proceeds to the next item.
func (e *Engine) RunItemSourcesStream(ctx context.Context, filePath string, sources []SourceWorker) (*RunSummary, error) {
	totalItems, _ := FastCountLines(filePath)
	if totalItems <= 0 {
		totalItems = 1
	}

	e.startTime = time.Now()

	if e.config.EnableUI {
		fmt.Print("\033[H\033[2J")
		HideCursor()
		defer ShowCursor()
	}

	lineChan, err := StreamFileLines(ctx, filePath, 64)
	if err != nil {
		return nil, err
	}

	ticker := time.NewTicker(e.config.PollInterval)
	defer ticker.Stop()

	completedItems := 0
	totalSources := len(sources)

	for item := range lineChan {
		select {
		case <-ctx.Done():
			KillAllActiveTmuxSessions()
			goto doneLoop
		default:
		}

		itemClean := sanitizeString(item)
		if e.config.EnableUI {
			e.config.Target = fmt.Sprintf("%s (%d/%d)", item, completedItems+1, totalItems)
		}

		type activeJob struct {
			task     Task
			sName    string
			doneFile string
		}
		jobs := make(map[string]*activeJob, totalSources)

		// Spawn all sources in parallel tmux sessions
		for _, src := range sources {
			tID := fmt.Sprintf("%s_%s", itemClean, src.Name)
			outFile := e.AllocWorkerOut(tID)
			cmd := src.BuildCommand(item, outFile)

			task := Task{
				ID:         tID,
				Command:    cmd,
				OutputFile: outFile,
			}

			sName := GenerateSessionName(tID, e.runID)
			doneFile := filepath.Join(e.config.WorkDir, fmt.Sprintf(".d_%s", sName))
			scriptFile := filepath.Join(e.config.WorkDir, fmt.Sprintf(".r_%s.sh", sName))

			scriptContent := fmt.Sprintf("#!/bin/sh\n%s\necho $? > \"%s\"\n", cmd, doneFile)
			if err := os.WriteFile(scriptFile, []byte(scriptContent), 0755); err != nil {
				continue
			}

			runCmd := fmt.Sprintf("sh \"%s\"", scriptFile)
			if err := StartTmuxSession(sName, runCmd); err != nil {
				_ = os.Remove(scriptFile)
				continue
			}

			jobs[sName] = &activeJob{
				task:     task,
				sName:    sName,
				doneFile: doneFile,
			}
		}

		// Wait loop for this item's sources
		for len(jobs) > 0 {
			select {
			case <-ctx.Done():
				KillAllActiveTmuxSessions()
				goto doneLoop
			case <-ticker.C:
				for sName, job := range jobs {
					// Check sentinel file
					if _, err := os.Stat(job.doneFile); err == nil {
						// Session completed naturally!
						unregisterTmuxSession(sName)
						_, _ = e.collector.DrainTaskOutput(job.task)
						e.collector.CleanupTaskFile(job.task.OutputFile)
						if !e.config.KeepTempFiles {
							_ = os.Remove(job.task.OutputFile)
						}
						_ = os.Remove(job.doneFile)
						delete(jobs, sName)
						e.stateMu.Lock()
						e.doneCount++
						e.stateMu.Unlock()
					} else {
						// Poll partial lines for live streaming
						_, _ = e.collector.DrainTaskOutput(job.task)
					}
				}

				if e.config.EnableUI {
					e.renderUI(totalItems * totalSources)
				}
			}
		}

		completedItems++
	}

doneLoop:
	if e.config.EnableUI {
		e.renderUI(totalItems * totalSources)
	}

	_ = e.collector.Close()
	if !e.config.KeepTempFiles {
		_ = os.RemoveAll(e.config.WorkDir)
	}

	summary := &RunSummary{
		TotalTasks:     completedItems * totalSources,
		CompletedTasks: completedItems * totalSources,
		TotalHits:      e.collector.TotalHits(),
		Duration:       time.Since(e.startTime),
		MergedOutput:   e.config.MergedOutputFile,
	}

	if e.config.EnableUI {
		RenderSummaryBox(*summary)
	}

	return summary, nil
}

// RunStream executes tasks streamed directly from a channel in parallel background sessions.
// Memory usage remains flat and minimal (under 20MB) regardless of task count.
func (e *Engine) RunStream(ctx context.Context, taskChan <-chan Task, totalEstimate int) (*RunSummary, error) {
	e.startTime = time.Now()

	if e.config.EnableUI {
		fmt.Print("\033[H\033[2J")
		HideCursor()
		defer ShowCursor()
	}

	limit := e.config.Concurrency
	if limit <= 0 {
		limit = 50 // High performance default
	}
	sem := make(chan struct{}, limit)

	var dispatchWg sync.WaitGroup
	var workersWg sync.WaitGroup

	dispatchWg.Add(1)
	go func() {
		defer dispatchWg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case task, ok := <-taskChan:
				if !ok {
					return
				}

				select {
				case <-ctx.Done():
					return
				case sem <- struct{}{}:
				}

				workersWg.Add(1)
				go func(t Task) {
					defer func() {
						<-sem
						workersWg.Done()
					}()

					e.executeTaskSession(ctx, t)
				}(task)
			}
		}
	}()

	ticker := time.NewTicker(e.config.PollInterval)
	defer ticker.Stop()

	doneWaitChan := make(chan struct{})
	go func() {
		dispatchWg.Wait()
		workersWg.Wait()
		close(doneWaitChan)
	}()

engineLoop:
	for {
		select {
		case <-ctx.Done():
			KillAllActiveTmuxSessions()
			break engineLoop

		case <-doneWaitChan:
			e.pollActiveSessions()
			break engineLoop

		case <-ticker.C:
			e.pollActiveSessions()
			e.checkTimeouts()

			if e.config.EnableUI {
				e.renderUI(totalEstimate)
			}
		}
	}

	if e.config.EnableUI {
		e.renderUI(totalEstimate)
	}

	_ = e.collector.Close()

	if !e.config.KeepTempFiles {
		_ = os.RemoveAll(e.config.WorkDir)
	}

	e.stateMu.Lock()
	done := e.doneCount
	failed := e.failedCount
	e.stateMu.Unlock()

	summary := &RunSummary{
		TotalTasks:     done + failed,
		CompletedTasks: done,
		FailedTasks:    failed,
		TotalHits:      e.collector.TotalHits(),
		Duration:       time.Since(e.startTime),
		MergedOutput:   e.config.MergedOutputFile,
	}

	if e.config.EnableUI {
		RenderSummaryBox(*summary)
	}

	return summary, nil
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

	doneFile := filepath.Join(e.config.WorkDir, fmt.Sprintf(".d_%s", sessionName))
	scriptFile := filepath.Join(e.config.WorkDir, fmt.Sprintf(".r_%s.sh", sessionName))

	defer func() {
		e.activeSessionsMu.Lock()
		delete(e.activeSessions, sessionName)
		e.activeSessionsMu.Unlock()

		_ = os.Remove(doneFile)
		_ = os.Remove(scriptFile)

		// Drain output lines into collector and clean up worker file immediately
		_, _ = e.collector.DrainTaskOutput(t)
		e.collector.CleanupTaskFile(t.OutputFile)
		if !e.config.KeepTempFiles && t.OutputFile != "" {
			_ = os.Remove(t.OutputFile)
		}
	}()

	scriptContent := fmt.Sprintf("#!/bin/sh\n%s\necho $? > \"%s\"\n", t.Command, doneFile)
	if err := os.WriteFile(scriptFile, []byte(scriptContent), 0755); err != nil {
		scriptFile = ""
	}

	runCmd := t.Command
	if scriptFile != "" {
		runCmd = fmt.Sprintf("sh \"%s\"", scriptFile)
	}

	err := StartTmuxSession(sessionName, runCmd)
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

	// 100ms ticker for responsive task completion
	sessionTicker := time.NewTicker(100 * time.Millisecond)
	defer sessionTicker.Stop()

	ticks := 0
	for {
		select {
		case <-ctx.Done():
			KillTmuxSession(sessionName)
			return
		case <-sessionTicker.C:
			ticks++

			// 1. Fast, non-forking sentinel check (takes 0.0001ms, 0% CPU)
			if scriptFile != "" {
				if _, err := os.Stat(doneFile); err == nil {
					unregisterTmuxSession(sessionName)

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

			// 2. Fallback check every 20 ticks (2 seconds)
			if ticks%20 == 0 {
				if !IsTmuxSessionAlive(sessionName) {
					unregisterTmuxSession(sessionName)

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
}

// pollActiveSessions drains lines from currently running sessions in real-time.
func (e *Engine) pollActiveSessions() {
	e.activeSessionsMu.Lock()
	activeTasks := make([]Task, 0, len(e.activeSessions))
	for _, info := range e.activeSessions {
		activeTasks = append(activeTasks, info.task)
	}
	e.activeSessionsMu.Unlock()

	for _, task := range activeTasks {
		_, _ = e.collector.DrainTaskOutput(task)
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
			KillTmuxSession(sessionName)
			delete(e.activeSessions, sessionName)

			e.stateMu.Lock()
			e.failedCount++
			e.doneCount++
			e.stateMu.Unlock()
		}
	}
}

func (e *Engine) updateSpeedMetrics() {
	e.speedMu.Lock()
	defer e.speedMu.Unlock()

	now := time.Now()
	if e.lastSpeedCalcTime.IsZero() {
		e.lastSpeedCalcTime = e.startTime
		e.lastSpeedHits = 0
		e.lastSpeedTasks = 0
		return
	}

	dt := now.Sub(e.lastSpeedCalcTime).Seconds()
	if dt >= 0.3 {
		currentHits := e.collector.TotalHits()

		e.stateMu.Lock()
		currentTasks := e.doneCount
		e.stateMu.Unlock()

		deltaHits := currentHits - e.lastSpeedHits
		deltaTasks := currentTasks - e.lastSpeedTasks

		if deltaHits >= 0 {
			e.liveHitsSpeed = float64(deltaHits) / dt
		}
		if deltaTasks >= 0 {
			e.liveTasksSpeed = float64(deltaTasks) / dt
		}

		e.lastSpeedCalcTime = now
		e.lastSpeedHits = currentHits
		e.lastSpeedTasks = currentTasks
	}
}

func (e *Engine) renderUI(totalTasks int) {
	e.updateSpeedMetrics()

	e.activeSessionsMu.Lock()
	activeCount := len(e.activeSessions)
	e.activeSessionsMu.Unlock()

	e.stateMu.Lock()
	done := e.doneCount
	e.stateMu.Unlock()

	e.speedMu.Lock()
	tasksSpeed := e.liveTasksSpeed
	e.speedMu.Unlock()

	elapsedSec := time.Since(e.startTime).Seconds()
	if tasksSpeed <= 0 && elapsedSec > 0 && done > 0 {
		tasksSpeed = float64(done) / elapsedSec
	}

	if totalTasks < done {
		totalTasks = done
	}

	RenderUIDashboard(UIState{
		Title:          e.config.Title,
		Target:         e.config.Target,
		OutputFile:     e.config.MergedOutputFile,
		ActiveSessions: activeCount,
		MaxConcurrency: e.config.Concurrency,
		DoneTasks:      done,
		TotalTasks:     totalTasks,
		TotalHits:      e.collector.TotalHits(),
		HitsLabel:      e.config.HitsLabel,
		LiveTasksSpeed: tasksSpeed,
		StartTime:      e.startTime,
	})
}
