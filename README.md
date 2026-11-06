
# Quantum Engine

[![Go Version](https://img.shields.io/badge/Go-1.22%2B-blue.svg)](https://golang.org)
[![Dependencies](https://img.shields.io/badge/Dependencies-Zero%20External-brightgreen.svg)](#)
[![Architecture](https://img.shields.io/badge/Architecture-Parallel%20Session%20Orchestration-orange.svg)](#)

**Quantum Engine** is a universal, zero-dependency, high-performance parallel execution framework for Go (Golang). It orchestrates large, intensive workloads across isolated background sessions with real-time result streaming, global deduplication, concurrency control (`-c`), and a live terminal dashboard.

Designed for cyber security researchers, recon tools, brute-forcers, port scanners, and heavy batch processors where traditional single-process goroutines get blocked by network limits, socket freezes, or unhandled tool crashes.

---

## 🌟 Why Quantum Engine?

Traditional tools run all concurrent tasks inside a single Go runtime process. If an external script, network request, or CLI tool hangs or crashes, the entire program stalls.

**Quantum Engine provides:**
- **True Process Isolation:** Every task executes in its own isolated detached session. One failing or hanging task never affects the rest of the fleet.
- **Bypasses Single-Process Bottlenecks:** System socket limits, file descriptor ceilings, and memory contention are distributed across isolated workers.
- **Dynamic Concurrency Control (`-c` flag):** Set max simultaneous active sessions (e.g. `-c 100`). Tasks are queued and automatically dispatched as active sessions complete.
- **Real-Time Result Streaming & Deduplication:** As workers write lines to disk, the Engine tails them in real-time, removes duplicates globally, and writes them directly to the final merged file.
- **Interactive Terminal Dashboard:** Live ANSI status display tracking progress percentage, active sessions, completed workers, discovered items, speed, and elapsed time.
- **Zero Orphan Sessions:** Global signal traps guarantee that pressing `Ctrl+C` cleanly terminates all background sessions immediately.

---

## 📁 Repository Layout

```
.
├── engine.go       # Central orchestrator: concurrency queue, worker dispatch, timeouts
├── session.go      # Low-level session lifecycle: spawn, poll, kill, signal cleanup
├── task.go         # Task definitions, result structures, and universal chunking helpers
├── collector.go    # Real-time streaming file tailer & global deduplicator
├── ui.go           # Live ANSI interactive terminal dashboard
├── doc.go          # In-code Go package documentation & Banglish handbook
├── README.md       # Comprehensive developer & AI agent guide
```

---

## 🚀 Quickstart (3 Simple Steps)

You can drop the `quantum_engine` package directly into any project or import it as a Go module.

### Step 1: Initialize the Engine
```go
import "quantum_engine"

cfg := quantum_engine.DefaultConfig()
cfg.Concurrency = 100                 // Set max concurrent sessions (-c flag). 0 = unlimited.
cfg.MergedOutputFile = "results.txt"  // Automatically aggregates all unique results here
cfg.Title = "RECON SCANNER v2.0"      // Terminal dashboard header
cfg.HitsLabel = "Subdomains Found"    // Metric label shown in UI
cfg.Deduplicate = true                // Globally deduplicate findings in real-time

engine, err := quantum_engine.New(cfg)
if err != nil {
    log.Fatalf("Failed to initialize engine: %v", err)
}
```

### Step 2: Queue Your Tasks
```go
// Add tasks individually or via engine.AddTasks([]quantum_engine.Task)
for _, target := range targets {
    engine.AddTask(quantum_engine.Task{
        ID:      target,
        Command: fmt.Sprintf("./worker -target %s -out /tmp/out_%s.txt", target, target),
        OutputFile: fmt.Sprintf("/tmp/out_%s.txt", target),
    })
}
```

### Step 3: Run with Context
```go
summary, err := engine.Run(context.Background())
if err != nil {
    log.Fatalf("Run failed: %v", err)
}

fmt.Printf("Completed in %v | Total Unique Findings: %d\n", summary.Duration, summary.TotalHits)
```

---

## 🧩 Built-in Universal Chunking Helpers

Quantum Engine includes built-in chunking utilities in `task.go` to split heavy workloads across sessions:

### 1. Wordlist Chunking (for Hash / Password Cracking)
```go
// Splits a 1,000-word password list into 10 chunk files of 100 words each:
chunkFiles, err := quantum_engine.SplitWordlistIntoChunkFiles("passwords.txt", 100, "/tmp/chunks")

for i, chunkPath := range chunkFiles {
    engine.AddTask(quantum_engine.Task{
        ID:         fmt.Sprintf("chunk_%02d", i+1),
        Command:    fmt.Sprintf("hashcat -m 0 target_hash.txt %s --outfile=/tmp/res_%d.txt", chunkPath, i+1),
        OutputFile: fmt.Sprintf("/tmp/res_%d.txt", i+1),
    })
}
```

### 2. Port Range Chunking (for Fast Port Scanning)
```go
// Divides ports 1 through 65535 into chunks of 500 ports each:
portChunks := quantum_engine.GeneratePortChunks(1, 65535, 500)

for _, chunk := range portChunks {
    engine.AddTask(quantum_engine.Task{
        ID:      fmt.Sprintf("ports_%d_%d", chunk.StartPort, chunk.EndPort),
        Command: fmt.Sprintf("./scanner -host %s -start %d -end %d -o /tmp/port_%d.out", host, chunk.StartPort, chunk.EndPort, chunk.StartPort),
        OutputFile: fmt.Sprintf("/tmp/port_%d.out", chunk.StartPort),
    })
}
```

### 3. Generic Slice Chunking
```go
// Split any generic slice ([]string, []int, []Struct) into sub-slices:
batches := quantum_engine.ChunkSlice(largeDomainList, 50)
```

---

## 💡 Real-World Integration Patterns

### Pattern A: Multi-Source OSINT Scraping (e.g. 70 Sources in Parallel)
```go
sources := []string{"crtsh", "shodan", "alienvault", "censys", "virustotal", ...} // 70 sources

cfg := quantum_engine.DefaultConfig()
cfg.Concurrency = 20 // Process 20 sources simultaneously
cfg.MergedOutputFile = "subdomains.txt"
cfg.Title = "SUBDOMAIN ENUMERATION: example.com"
cfg.HitsLabel = "Subdomains"

engine, _ := quantum_engine.New(cfg)

for _, src := range sources {
    engine.AddTask(quantum_engine.Task{
        ID:      src,
        Command: fmt.Sprintf("./subx_worker -source %s -domain example.com -o /tmp/%s.txt", src, src),
        OutputFile: fmt.Sprintf("/tmp/%s.txt", src),
    })
}

summary, _ := engine.Run(context.Background())
```

### Pattern B: Reverse IP Lookup (Reference Implementation in `/testing`)
Given a file `domains.txt` containing 1,000 domains, process them in parallel across 100 concurrent sessions:
```bash
cd testing
./test -l domains.txt -c 100 -o output_domains.txt
```
**Architecture:**
1. Master binary parses `domains.txt` and starts Quantum Engine with `Concurrency: 100`.
2. Each worker resolves the domain's IPv4 address and queries `https://api.dnsrift.net/reverse-ip-lookup?ip=<ip>`.
3. Discovered domains in `domain_list` are streamed line-by-line.
4. Quantum Engine collects, deduplicates, and saves them to `output_domains.txt` with live dashboard metrics.

---

## ⚙️ Configuration Reference (`quantum_engine.Config`)

| Field | Type | Default | Description |
|---|---|---|---|
| `Concurrency` | `int` | `0` | **The `-c` flag.** Maximum concurrent active sessions (0 = unlimited). |
| `PerTaskTimeout` | `time.Duration` | `0` | Max duration allowed per session before it is killed (0 = no timeout). |
| `WorkDir` | `string` | `os.TempDir()/quantum_<id>` | Directory for worker outputs and chunk files. |
| `MergedOutputFile` | `string` | `""` | File path where all collected results are aggregated. |
| `Deduplicate` | `bool` | `true` | When true, only unique lines are saved and counted. |
| `EnableUI` | `bool` | `true` | Displays the live ANSI terminal progress dashboard. |
| `Title` | `string` | `"QUANTUM ENGINE | PARALLEL ORCHESTRATOR"` | Header title for the UI box. |
| `HitsLabel` | `string` | `"Hits Found"` | Label for results metric in the UI (e.g. "Domains", "Hashes"). |
| `PollInterval` | `time.Duration` | `200ms` | Frequency for checking worker status and reading new output. |
| `KeepTempFiles` | `bool` | `false` | If true, preserves temporary worker files in `WorkDir`. |
| `OnResult` | `func(line, task)` | `nil` | Live callback invoked whenever a new finding is collected. |
| `OnTaskComplete` | `func(result)` | `nil` | Callback invoked whenever an individual task completes. |

---

## 🖥️ Live Terminal Dashboard Example

When `EnableUI: true` is active, Quantum Engine renders a clean dashboard in the terminal:

```text
┌────────────────────────────────────────────────────────────────────┐
│ QUANTUM REVERSE-IP | TARGETS: 5 DOMAINS                            │
├────────────────────────────────────────────────────────────────────┤
│ Progress: [██████████████████████████████████] 100%                │
│ Active Sessions: 0 (Max: 100)  │  Workers Done: 5/5                │
│ Domains Discovered: 21,300  │  Speed: 1.5 tasks/s  │  Time: 3s     │
└────────────────────────────────────────────────────────────────────┘

=== Scan Completed Successfully ===
Total Target Domains: 5
Completed Sessions:   5
Unique Domains Found: 21,300
Time Taken:           3.43 seconds
Results Saved To:     domains_output.txt
```

---

## 🤖 Instructions for AI Coding Agents

If you are an AI assistant or coding agent asked to integrate or use this repository in a project:

1. **Importing the Engine:**
   - If in the same repository: import `"quantum_engine"` (or add `replace quantum_engine => ./path/to/quantum_engine` in `go.mod`).
   - If using as an external package: `require quantum_engine v0.0.0` with standard Go module resolution.
2. **How to structure your application:**
   - Accept `-c` as an integer CLI flag for concurrency (pass to `cfg.Concurrency`).
   - Break the input work (lines, files, wordlists, IPs, ports, URLs) into individual items or chunks using helpers in `task.go`.
   - For each item, build a `quantum_engine.Task` containing a shell `Command` and an `OutputFile`.
   - Call `engine.Run(ctx)` and let Quantum Engine handle concurrency, polling, deduplication, and UI.
3. **Worker Command Best Practice:**
   - Workers should output results line-by-line into their assigned `OutputFile` (e.g. `fmt.Println(finding)` redirected or written to file).
   - Quantum Engine's `collector.go` will automatically stream new lines from that file while the session is running.
4. **No External Dependencies Required:**
   - The entire `quantum_engine` package uses only standard Go packages (`sync`, `os`, `os/exec`, `bufio`, `net`, `time`, `context`).
   - System requirement: Linux system with background session support.

---


## Author

- Twitter: [[hackerronin](https://x.com/l1ackerronin)]
- Telegram: [[hackerronin](https://t.me/hackerronin)]
- LinkedIn: [[hackerronin](https://www.linkedin.com/in/l1ackerronin/)]
- Email: [nahid@prohorix.com]
