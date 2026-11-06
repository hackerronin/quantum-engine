package quantum_engine

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Task represents an individual unit of work to be executed inside a dedicated tmux session.
// In Quantum Engine, each Task gets its own isolated tmux worker process.
type Task struct {
	// ID is a unique human-readable identifier for this task (e.g. "source_crtsh", "chunk_01", "ports_1_100").
	ID string

	// Command is the exact shell command line string to run inside the tmux session.
	// Example: "python3 worker.py --target example.com --out /tmp/out.txt"
	// Example: "john --wordlist=/tmp/chunk_01.txt --format=raw-md5 hashes.txt"
	Command string

	// OutputFile is the file path where the task worker writes its results line-by-line.
	// If left empty, Quantum Engine will automatically allocate a temp output file in WorkDir.
	OutputFile string

	// Metadata holds arbitrary key-value pairs for context (e.g. target host, source name, chunk index).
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

// ============================================================================
// UNIVERSAL CHUNKING UTILITIES
// These helpers make it trivial to split large workloads (wordlists, ports,
// domains, APIs) into chunks for parallel tmux execution.
// ============================================================================

// ChunkSlice splits any generic slice into sub-slices of maximum size 'chunkSize'.
// Example: ChunkSlice([]string{"a","b","c","d","e"}, 2) => [["a","b"], ["c","d"], ["e"]]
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
// Example: GeneratePortChunks(1, 100, 10) creates 10 chunks of 10 ports each (1-10, 11-20, ...).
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

// SplitWordlistIntoChunkFiles splits a large wordlist file into multiple smaller chunk files
// saved in destDir. Returns the list of created chunk file paths.
// Example: A 1,000-word file split with wordsPerChunk=100 creates 10 files with 100 words each.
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
