package quantum_engine

import (
	"fmt"
	"strings"
	"time"
)

// ANSI color and style formatting constants
const (
	ansiReset   = "\033[0m"
	ansiBold    = "\033[1m"
	ansiDim     = "\033[2m"
	ansiRed     = "\033[31m"
	ansiGreen   = "\033[32m"
	ansiYellow  = "\033[33m"
	ansiBlue    = "\033[34m"
	ansiMagenta = "\033[35m"
	ansiCyan    = "\033[36m"
	ansiWhite   = "\033[37m"
	ansiGray    = "\033[90m"

	// Professional UTF-8 box drawing characters
	boxHLine    = "─"
	boxVLine    = "│"
	boxTLCorner = "┌"
	boxTRCorner = "┐"
	boxBLCorner = "└"
	boxBRCorner = "┘"
	boxLCross   = "├"
	boxRCross   = "┤"

	// Progress bar blocks
	progFull  = "█"
	progThree = "▉"
	progTwo   = "▊"
	progOne   = "▋"
	progEmpty = "░"
)

// UIState encapsulates the real-time metrics displayed on the dashboard.
type UIState struct {
	Title          string
	ActiveSessions int
	MaxConcurrency int
	DoneTasks      int
	TotalTasks     int
	TotalHits      int
	HitsLabel      string
	StartTime      time.Time
}

// RenderUIDashboard prints an interactive dashboard to stdout.
func RenderUIDashboard(state UIState) {
	// Hide cursor and clear screen / move home
	fmt.Print("\033[H\033[2J")

	elapsed := time.Since(state.StartTime).Round(time.Second)
	totalTasks := state.TotalTasks
	if totalTasks < 1 {
		totalTasks = 1
	}

	percent := (state.DoneTasks * 100) / totalTasks
	if percent > 100 {
		percent = 100
	}

	// Calculate speed
	secs := time.Since(state.StartTime).Seconds()
	speed := 0.0
	if secs > 0 {
		speed = float64(state.DoneTasks) / secs
	}

	boxWidth := 68
	title := state.Title
	if title == "" {
		title = "QUANTUM ENGINE | PARALLEL ORCHESTRATOR"
	}

	// 1. Top border
	fmt.Printf("%s%s%s%s%s\n", ansiCyan, boxTLCorner, strings.Repeat(boxHLine, boxWidth), boxTRCorner, ansiReset)

	// 2. Title bar
	fmt.Printf("%s%s%s %s%-*s%s %s%s\n",
		ansiCyan, boxVLine, ansiReset,
		ansiBold+ansiCyan, boxWidth-2, title, ansiReset,
		ansiCyan, boxVLine+ansiReset)

	// 3. Separator
	fmt.Printf("%s%s%s%s%s\n", ansiCyan, boxLCross, strings.Repeat(boxHLine, boxWidth), boxRCross, ansiReset)

	// 4. Progress bar line
	barWidth := 34
	filledChars := (percent * barWidth) / 100
	emptyChars := barWidth - filledChars
	if emptyChars < 0 {
		emptyChars = 0
	}

	progressBar := fmt.Sprintf("%s%s%s%s",
		ansiGreen, strings.Repeat(progFull, filledChars),
		ansiGray, strings.Repeat(progEmpty, emptyChars))

	progressLine := fmt.Sprintf("Progress: [%s%s] %s%3d%%%s",
		progressBar, ansiReset, ansiBold+ansiYellow, percent, ansiReset)
	printBoxRow(progressLine, boxWidth)

	// 5. Concurrency & Active Sessions line
	concStr := "Unlimited"
	if state.MaxConcurrency > 0 {
		concStr = fmt.Sprintf("%d", state.MaxConcurrency)
	}
	sessionsLine := fmt.Sprintf("Active Sessions: %s%d%s (Max: %s%s%s)  │  Workers Done: %s%d/%d%s",
		ansiBold+ansiGreen, state.ActiveSessions, ansiReset,
		ansiCyan, concStr, ansiReset,
		ansiBold+ansiWhite, state.DoneTasks, state.TotalTasks, ansiReset)
	printBoxRow(sessionsLine, boxWidth)

	// 6. Hits & Speed line
	hitsLabel := state.HitsLabel
	if hitsLabel == "" {
		hitsLabel = "Hits Found"
	}
	hitsLine := fmt.Sprintf("%s: %s%d%s  │  Speed: %s%.1f tasks/s%s  │  Time: %s%s%s",
		hitsLabel,
		ansiBold+ansiMagenta, state.TotalHits, ansiReset,
		ansiYellow, speed, ansiReset,
		ansiCyan, elapsed, ansiReset)
	printBoxRow(hitsLine, boxWidth)

	// 7. Bottom border
	fmt.Printf("%s%s%s%s%s\n", ansiCyan, boxBLCorner, strings.Repeat(boxHLine, boxWidth), boxBRCorner, ansiReset)
}

func printBoxRow(contentWithAnsi string, boxWidth int) {
	visibleLen := stripAnsiLen(contentWithAnsi)
	padding := boxWidth - 2 - visibleLen
	if padding < 0 {
		padding = 0
	}
	fmt.Printf("%s%s%s %s%s %s%s\n",
		ansiCyan, boxVLine, ansiReset,
		contentWithAnsi,
		strings.Repeat(" ", padding),
		ansiCyan, boxVLine+ansiReset)
}

func stripAnsiLen(s string) int {
	inEscape := false
	length := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\033' {
			inEscape = true
			continue
		}
		if inEscape {
			if s[i] == 'm' {
				inEscape = false
			}
			continue
		}
		length++
	}
	return length
}

// ShowCursor restores terminal cursor visibility.
func ShowCursor() {
	fmt.Print("\033[?25h")
}

// HideCursor hides terminal cursor during dashboard rendering.
func HideCursor() {
	fmt.Print("\033[?25l")
}
