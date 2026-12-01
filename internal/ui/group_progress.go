package ui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

type groupStage int

const (
	groupStagePreparing groupStage = iota
	groupStageInterests
	groupStageReading
	groupStageCombining
)

var groupStageLabels = map[groupStage]string{
	groupStagePreparing: "Preparing",
	groupStageInterests: "Updating interests",
	groupStageReading:   "Reading articles",
	groupStageCombining: "Combining themes",
}

// groupEstimateAfter is how many requests must finish before their average is
// worth projecting forward.
const groupEstimateAfter = 3

// groupJob is one running summary. The generating goroutine writes its progress
// and the view reads it on each spinner tick.
type groupJob struct {
	cancel context.CancelFunc

	mu                   sync.Mutex
	stage                groupStage
	done, total          int
	cancelled            bool
	started, readStarted time.Time
}

func (j *groupJob) set(stage groupStage, done, total int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if stage == groupStageReading && j.readStarted.IsZero() {
		j.readStarted = time.Now()
	}
	j.stage, j.done, j.total = stage, done, total
}

// report is the job's ai.GroupProgress.
func (j *groupJob) report(done, total int, combining bool) {
	stage := groupStageReading
	if combining {
		stage = groupStageCombining
	}
	j.set(stage, done, total)
}

func (j *groupJob) stop() {
	j.mu.Lock()
	j.cancelled = true
	j.mu.Unlock()
	if j.cancel != nil {
		j.cancel()
	}
}

func (j *groupJob) counts() (done, total int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.done, j.total
}

// lines renders the job for the content pane, no wider than width.
func (j *groupJob) lines(spinner string, width int, plain bool, now time.Time) []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.cancelled {
		return []string{spinner + " Cancelling…"}
	}
	lines := []string{spinner + " " + groupStageLabels[j.stage]}
	elapsed := formatElapsed(now.Sub(j.started)) + " elapsed"
	if j.total > 0 {
		cells := clamp(width, 1, 30)
		filled := cells * j.done / j.total
		full, empty := "█", "░"
		if plain {
			full, empty = "#", "-"
		}
		lines = append(lines,
			strings.Repeat(full, filled)+strings.Repeat(empty, cells-filled),
			fmt.Sprintf("%d of %d AI calls · %d%%", j.done, j.total, 100*j.done/j.total))
		if j.done >= groupEstimateAfter && j.done < j.total {
			left := now.Sub(j.readStarted) / time.Duration(j.done) * time.Duration(j.total-j.done)
			elapsed += " · about " + formatElapsed(left) + " left"
		}
	}
	return append(lines, elapsed, "esc  Cancel (from the article list)")
}

func formatElapsed(d time.Duration) string {
	d = max(0, d).Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
}

// groupStatusPart is the status bar note for summaries running out of sight.
func (m Model) groupStatusPart() string {
	if len(m.group.busy) == 0 || (m.groupSelected() && m.group.busy[m.group.key] != nil) {
		return ""
	}
	done, total := 0, 0
	for _, job := range m.group.busy {
		d, t := job.counts()
		done, total = done+d, total+t
	}
	if total == 0 {
		return "summarizing…"
	}
	return fmt.Sprintf("summarizing %d%%", 100*done/total)
}
