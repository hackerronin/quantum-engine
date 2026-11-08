package quantum_engine

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Task represents an individual unit of work to be executed inside a dedicated tmux session.
// In Quantum Engine, each Task gets its own isolated tmux worker process.
type Task struct {
	// ID is a unique human-readable identifier for this task (e.g. "source_crtsh", "chunk_01", "b104").
	ID string

	// Command is the exact shell command line string to run inside the tmux session.
	// Example: "python3 worker.py --target example.com --out /tmp/out.txt"
	// Example: "./subx -d hackerone.com -source crtsh -worker-out /tmp/out.txt"
	Command string

	// OutputFile is the file path where the task worker writes its results line-by-line.
	// If left empty, Quantum Engine will automatically allocate a temp output file in WorkDir.
	OutputFile string

	// Metadata holds arbitrary key-value pairs for context (e.g. target host, source name, batch index).
	Metadata map[string]string
}

// TaskResult contains the final execution state and collected results for a completed Task.
type TaskResult struct {
	TaskID     string
	ExitCode   int
	OutputFile string
	Duration   time.Duration
	LineCount  int
	Error      error
	Metadata   map[string]string
}

// BatchChunk represents a batch input file created on-the-fly for grouped parallel processing.
type BatchChunk struct {
	ID        string
	FilePath  string
	ItemCount int
}

// SourceWorker defines a multi-source worker for item-by-item parallel scanning (like SubX).
type SourceWorker struct {
	Name         string
	BuildCommand func(item string, workerOut string) string
}

// ============================================================================
// UNIVERSAL STREAMING & CHUNKING UTILITIES
// These helpers eliminate RAM usage when processing massive lists (50M+ lines).
// ============================================================================

// FastCountLines quickly counts total lines in large files (e.g. 500MB - 10GB+)
// using Linux's hardware-accelerated SIMD `wc -l` when available, falling back
// to 1MB buffered chunk scanning with zero memory allocation.
func FastCountLines(filePath string) (int, error) {
	// 1. Try native GNU wc -l for ultra-fast C/SIMD speed (< 0.05s on 500MB)
	out, err := exec.Command("wc", "-l", filePath).Output()
	if err == nil {
		fields := strings.Fields(string(out))
		if len(fields) > 0 {
			if cnt, convErr := strconv.Atoi(fields[0]); convErr == nil && cnt >= 0 {
				return cnt, nil
			}
		}
	}

	// 2. High-performance fallback: 1MB chunked byte scan
	f, err := os.Open(filePath)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	buf := make([]byte, 1024*1024) // 1MB buffer
	count := 0
	lineSep := []byte{'\n'}

	for {
		n, err := f.Read(buf)
		if n > 0 {
			count += bytes.Count(buf[:n], lineSep)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return count, err
		}
	}
	return count, nil
}

// StreamFileLines opens any massive file (even 100GB) and streams its non-empty,
// trimmed lines through a buffered channel without loading content into RAM.
func StreamFileLines(ctx context.Context, filePath string, bufferSize int) (<-chan string, error) {
	if bufferSize <= 0 {
		bufferSize = 256
	}

	file, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open file %s: %w", filePath, err)
	}

	outChan := make(chan string, bufferSize)

	go func() {
		defer close(outChan)
		defer file.Close()

		scanner := bufio.NewScanner(file)
		// 64KB initial buffer, expandable to 1MB per line if needed
		buf := make([]byte, 64*1024)
		scanner.Buffer(buf, 1024*1024)

		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}

			select {
			case <-ctx.Done():
				return
			case outChan <- line:
			}
		}
	}()

	return outChan, nil
}

// StreamFileBatches reads a large input file and produces small batch files on-the-fly
// inside destDir, streaming them as BatchChunk structs.
// Only `bufferSize` batch files exist in storage/RAM at any given moment.
func StreamFileBatches(ctx context.Context, filePath string, batchSize int, destDir string, bufferSize int) (<-chan BatchChunk, int, error) {
	if batchSize <= 0 {
		batchSize = 50
	}
	if bufferSize <= 0 {
		bufferSize = 64
	}

	if err := os.MkdirAll(destDir, 0755); err != nil {
		return nil, 0, fmt.Errorf("failed to create batch dir: %w", err)
	}

	totalLines, _ := FastCountLines(filePath)
	estimatedBatches := (totalLines + batchSize - 1) / batchSize
	if estimatedBatches <= 0 {
		estimatedBatches = 1
	}

	outChan := make(chan BatchChunk, bufferSize)

	go func() {
		defer close(outChan)

		file, err := os.Open(filePath)
		if err != nil {
			return
		}
		defer file.Close()

		scanner := bufio.NewScanner(file)
		buf := make([]byte, 64*1024)
		scanner.Buffer(buf, 1024*1024)

		var currentBatch []string
		batchCounter := 1

		writeBatch := func(items []string, id int) (BatchChunk, error) {
			bID := fmt.Sprintf("b%d", id)
			bPath := filepath.Join(destDir, fmt.Sprintf("in_%s.txt", bID))
			f, err := os.Create(bPath)
			if err != nil {
				return BatchChunk{}, err
			}
			w := bufio.NewWriter(f)
			for _, item := range items {
				_, _ = w.WriteString(item + "\n")
			}
			_ = w.Flush()
			_ = f.Close()

			return BatchChunk{
				ID:        bID,
				FilePath:  bPath,
				ItemCount: len(items),
			}, nil
		}

		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}

			currentBatch = append(currentBatch, line)
			if len(currentBatch) >= batchSize {
				chunk, err := writeBatch(currentBatch, batchCounter)
				if err == nil {
					batchCounter++
					select {
					case <-ctx.Done():
						return
					case outChan <- chunk:
					}
				}
				currentBatch = nil
			}
		}

		if len(currentBatch) > 0 {
			chunk, err := writeBatch(currentBatch, batchCounter)
			if err == nil {
				select {
				case <-ctx.Done():
					return
				case outChan <- chunk:
				}
			}
		}
	}()

	return outChan, estimatedBatches, nil
}

// ChunkSlice splits any generic slice into sub-slices of maximum size 'chunkSize'.
func ChunkSlice[T any](items []T, chunkSize int) [][]T {
	if chunkSize <= 0 {
		chunkSize = 1
	}
	var chunks [][]T
	for i := 0; i < len(items); i += chunkSize {
		end := i + chunkSize
		if end > len(items) {
			end = len(items)
		}
		chunks = append(chunks, items[i:end])
	}
	return chunks
}

// PortRangeChunk represents a start and end TCP/UDP port range.
type PortRangeChunk struct {
	StartPort int
	EndPort   int
}

// GeneratePortChunks divides a port range (e.g., 1 to 65535) into chunks.
func GeneratePortChunks(startPort, endPort, chunkSize int) []PortRangeChunk {
	if chunkSize <= 0 {
		chunkSize = 100
	}
	if startPort < 1 {
		startPort = 1
	}
	if endPort < startPort {
		endPort = startPort
	}

	var chunks []PortRangeChunk
	for current := startPort; current <= endPort; current += chunkSize {
		nextEnd := current + chunkSize - 1
		if nextEnd > endPort {
			nextEnd = endPort
		}
		chunks = append(chunks, PortRangeChunk{
			StartPort: current,
			EndPort:   nextEnd,
		})
	}
	return chunks
}

// SplitWordlistIntoChunkFiles splits a wordlist file into multiple smaller chunk files.
func SplitWordlistIntoChunkFiles(wordlistPath string, wordsPerChunk int, destDir string) ([]string, error) {
	if wordsPerChunk <= 0 {
		wordsPerChunk = 100
	}

	if err := os.MkdirAll(destDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create chunk dir: %w", err)
	}

	file, err := os.Open(wordlistPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open wordlist %s: %w", wordlistPath, err)
	}
	defer file.Close()

	var chunkFiles []string
	scanner := bufio.NewScanner(file)

	chunkIdx := 1
	var currentChunkWords []string

	writeChunk := func(words []string, idx int) (string, error) {
		chunkPath := filepath.Join(destDir, fmt.Sprintf("chunk_%04d.txt", idx))
		f, err := os.Create(chunkPath)
		if err != nil {
			return "", err
		}
		defer f.Close()

		w := bufio.NewWriter(f)
		for _, word := range words {
			if _, err := w.WriteString(word + "\n"); err != nil {
				return "", err
			}
		}
		if err := w.Flush(); err != nil {
			return "", err
		}
		return chunkPath, nil
	}

	for scanner.Scan() {
		line := scanner.Text()
		currentChunkWords = append(currentChunkWords, line)

		if len(currentChunkWords) >= wordsPerChunk {
			path, err := writeChunk(currentChunkWords, chunkIdx)
			if err != nil {
				return nil, err
			}
			chunkFiles = append(chunkFiles, path)
			chunkIdx++
			currentChunkWords = nil
		}
	}

	if len(currentChunkWords) > 0 {
		path, err := writeChunk(currentChunkWords, chunkIdx)
		if err != nil {
			return nil, err
		}
		chunkFiles = append(chunkFiles, path)
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scanner error: %w", err)
	}

	return chunkFiles, nil
}
