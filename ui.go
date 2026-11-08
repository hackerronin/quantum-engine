package quantum_engine

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ANSI color and style formatting constants
const (
	ansiReset       = "\033[0m"
	ansiBold        = "\033[1m"
	ansiDim         = "\033[2m"
	ansiRed         = "\033[31m"
	ansiGreen       = "\033[32m"
	ansiYellow      = "\033[33m"
	ansiBlue        = "\033[34m"
	ansiMagenta     = "\033[35m"
	ansiCyan        = "\033[36m"
	ansiWhite       = "\033[37m"
	ansiGray        = "\033[90m"
	ansiBrightGreen = "\033[92m"
	ansiBrightCyan  = "\033[96m"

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
	progEmpty = "░"
)

var ansiRegex = regexp.MustCompile(`\x1b\[[0-9;]*[a-zA-Z]`)

// UIState encapsulates the real-time metrics displayed on the dashboard.
type UIState struct {
	Title          string
	Target         string
	OutputFile     string
	ActiveSessions int
	MaxConcurrency int
	DoneTasks      int
	TotalTasks     int
	TotalHits      int
	HitsLabel      string
	LiveTasksSpeed float64
	StartTime      time.Time
}

// RenderUIDashboard prints a lightweight, flicker-free, pixel-perfect interactive dashboard.
func RenderUIDashboard(state UIState) {
	fmt.Print("\033[H")

	elapsed := time.Since(state.StartTime).Round(time.Second)
	totalTasks := state.TotalTasks
	if totalTasks < 1 {
		totalTasks = 1
	}

	percent := (state.DoneTasks * 100) / totalTasks
	if percent > 100 {
		percent = 100
	}

	boxWidth := 68
	title := state.Title
	if title == "" {
		title = "QUANTUM ENGINE | PARALLEL ORCHESTRATOR"
	}

	// 1. Top border
	fmt.Printf("\033[2K%s%s%s%s%s\n", ansiCyan, boxTLCorner, strings.Repeat(boxHLine, boxWidth-2), boxTRCorner, ansiReset)

	// 2. Centered Title bar
	centeredTitle := centerString(title, boxWidth-4)
	printBoxRow(fmt.Sprintf("%s%s%s", ansiBold+ansiWhite, centeredTitle, ansiReset), boxWidth)

	// 3. Separator
	fmt.Printf("\033[2K%s%s%s%s%s\n", ansiCyan, boxLCross, strings.Repeat(boxHLine, boxWidth-2), boxRCross, ansiReset)

	// 4. Target row (if set)
	if state.Target != "" {
		targetStr := state.Target
		if visibleRuneLen(targetStr) > 44 {
			targetStr = targetStr[:41] + "..."
		}
		printAlignedRow("Target", targetStr, boxWidth)
	}

	// 5. Output row (if set)
	if state.OutputFile != "" {
		outStr := state.OutputFile
		if visibleRuneLen(outStr) > 44 {
			outStr = "..." + outStr[len(outStr)-41:]
		}
		printAlignedRow("Output", outStr, boxWidth)
	}

	// 6. Quantum / Active Sessions row
	concStr := "Unlimited"
	if state.MaxConcurrency > 0 {
		concStr = formatComma(state.MaxConcurrency)
	}
	quantumText := fmt.Sprintf("%s%d Active%s (Max: %s%s%s)  │  Done: %s%s / %s%s",
		ansiBold+ansiGreen, state.ActiveSessions, ansiReset,
		ansiCyan, concStr, ansiReset,
		ansiBold+ansiWhite, formatComma(state.DoneTasks), formatComma(state.TotalTasks), ansiReset)
	printAlignedRow("Quantum", quantumText, boxWidth)

	// 7. Discoveries / Hits row
	hitsLabel := state.HitsLabel
	if hitsLabel == "" {
		hitsLabel = "Discoveries"
	}
	speedTasksStr := fmt.Sprintf("%.1f tasks/s", state.LiveTasksSpeed)
	hitsText := fmt.Sprintf("%s%s%s  │  Speed: %s%s%s",
		ansiBold+ansiBrightGreen, formatComma(state.TotalHits), ansiReset,
		ansiYellow, speedTasksStr, ansiReset)
	printAlignedRow(hitsLabel, hitsText, boxWidth)

	// 8. Progress bar row
	barWidth := 30
	filledChars := (percent * barWidth) / 100
	emptyChars := barWidth - filledChars
	if filledChars < 0 {
		filledChars = 0
	}
	if emptyChars < 0 {
		emptyChars = 0
	}
	progressBar := fmt.Sprintf("[%s%s%s%s] %s%3d%%%s",
		ansiGreen, strings.Repeat(progFull, filledChars),
		ansiGray, strings.Repeat(progEmpty, emptyChars),
		ansiBold+ansiYellow, percent, ansiReset)
	printAlignedRow("Progress", progressBar, boxWidth)

	// 9. Bottom border
	fmt.Printf("\033[2K%s%s%s%s%s\n", ansiCyan, boxBLCorner, strings.Repeat(boxHLine, boxWidth-2), boxBRCorner, ansiReset)

	// 10. Elapsed time indicator centered below box
	timeStr := fmt.Sprintf("⏱ Running: %s", formatDuration(elapsed))
	fmt.Printf("\033[2K%s%s%s\n", ansiGray, centerString(timeStr, boxWidth), ansiReset)
}

// RenderSummaryBox renders the final scan completion box matching SubX and Quantum standards.
func RenderSummaryBox(summary RunSummary) {
	fmt.Print("\n")
	fmt.Printf("%s╔══════════════════════════════════════════════════════════╗%s\n", ansiBrightGreen, ansiReset)
	fmt.Printf("%s║           Quantum Parallel Scan Complete                 ║%s\n", ansiBrightGreen, ansiReset)
	fmt.Printf("%s╠══════════════════════════════════════════════════════════╣%s\n", ansiBrightGreen, ansiReset)
	fmt.Printf("%s║  Total Tasks Processed:   %-30s ║%s\n", ansiBrightGreen, formatComma(summary.CompletedTasks), ansiReset)
	fmt.Printf("%s║  Total Unique Discoveries: %-30s ║%s\n", ansiBrightGreen, formatComma(summary.TotalHits), ansiReset)
	fmt.Printf("%s║  Time Elapsed:            %-30s ║%s\n", ansiBrightGreen, summary.Duration.Round(time.Second), ansiReset)
	if summary.MergedOutput != "" {
		fmt.Printf("%s║  Results saved to:        %-30s ║%s\n", ansiBrightGreen, summary.MergedOutput, ansiReset)
	}
	fmt.Printf("%s╚══════════════════════════════════════════════════════════╝%s\n", ansiBrightGreen, ansiReset)
}

func printBoxRow(contentWithAnsi string, boxWidth int) {
	visLen := visibleRuneLen(contentWithAnsi)
	padding := boxWidth - 4 - visLen
	if padding < 0 {
		padding = 0
	}
	fmt.Printf("\033[2K%s%s%s %s%s %s%s\n",
		ansiCyan, boxVLine, ansiReset,
		contentWithAnsi,
		strings.Repeat(" ", padding),
		ansiCyan, boxVLine+ansiReset)
}

func printAlignedRow(label, value string, boxWidth int) {
	labelText := fmt.Sprintf("%-14s", label)
	content := fmt.Sprintf("%s : %s", labelText, value)

	visLen := visibleRuneLen(content)
	padding := boxWidth - 4 - visLen
	if padding < 0 {
		padding = 0
	}

	fmt.Printf("\033[2K%s%s%s %s%s %s%s\n",
		ansiCyan, boxVLine, ansiReset,
		content,
		strings.Repeat(" ", padding),
		ansiCyan, boxVLine+ansiReset)
}

func centerString(s string, width int) string {
	visLen := visibleRuneLen(s)
	if visLen >= width {
		return s
	}
	leftPad := (width - visLen) / 2
	rightPad := width - visLen - leftPad
	return strings.Repeat(" ", leftPad) + s + strings.Repeat(" ", rightPad)
}

func visibleRuneLen(s string) int {
	clean := ansiRegex.ReplaceAllString(s, "")
	return utf8.RuneCountInString(clean)
}

func formatComma(n int) string {
	in := strconv.Itoa(n)
	var out []byte
	l := len(in)
	for i := 0; i < l; i++ {
		if i > 0 && (l-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, in[i])
	}
	return string(out)
}

func formatDuration(d time.Duration) string {
	totalSecs := int(d.Seconds())
	hours := totalSecs / 3600
	mins := (totalSecs % 3600) / 60
	secs := totalSecs % 60
	if hours > 0 {
		return fmt.Sprintf("%02dh:%02dm:%02ds", hours, mins, secs)
	}
	return fmt.Sprintf("%02dm:%02ds", mins, secs)
}

// ShowCursor restores terminal cursor visibility.
func ShowCursor() {
	fmt.Print("\033[?25h")
}

// HideCursor hides terminal cursor during dashboard rendering.
func HideCursor() {
	fmt.Print("\033[?25l")
}
