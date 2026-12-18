package contract

import (
	"fmt"
	"math"
)

// ImportMaxSeconds keeps displayed/estimated import durations readable and integers small.
const ImportMaxSeconds = 100 * 3600

// CreateETA lets a card keep counting down between events, including during
// shutdown and when it attaches to another process halfway through a create.
type CreateETA struct {
	EndMS   int64 `json:"end_ms"`
	TotalMS int64 `json:"total_ms"`
}

type Progress struct {
	CreateETA CreateETA `json:"create_eta,omitzero"`
	Step      string    // launch / boot / tune / first_boot / ime / vulkan_fix / done; a game import: precheck / start / estimate / copy / install
	Message   string    // Chinese, for people
	Done      int
	Total     int
	// StepPercent is the local percentage within a reclaim stage (CLI); Done/Total is the whole job.
	StepPercent int `json:"-"`
	// BootComplete distinguishes the end of an individual Android boot from a
	// waiting heartbeat after create has rescaled Done to the whole job.
	BootComplete bool `json:"-"`
	// A game import's copy step (importProgress): the bytes of the current app moved and in all, the bytes per second
	// now and the seconds left for the whole import. Speed and Remaining are 0 while they are not known: no
	// remaining time is made up for a stage that moves no bytes or the first seconds of a transfer.
	DoneBytes, TotalBytes int64
	Speed, Remaining      float64
	// Estimate is the seconds the import is expected to take, on the estimate step before it starts.
	Estimate int
}

// Percent is Done as a whole percentage of Total (0 without a Total).
func (p Progress) Percent() int {
	if p.Total <= 0 {
		return 0
	}
	return max(0, min(100, p.Done*100/p.Total))
}

// ImportDurationText is a time in the words of the dialog and the command line: "不到 1 分钟" below a minute, then
// "约 N 分钟", and from an hour on "约 N 小时 M 分钟" ("约 N 小时" on the hour).
func ImportDurationText(seconds float64) string {
	if !(seconds >= 60) {
		return "不到 1 分钟"
	}
	minutes := int(math.Round(min(seconds, ImportMaxSeconds) / 60))
	if minutes < 60 {
		return fmt.Sprintf("约 %d 分钟", minutes)
	}
	if m := minutes % 60; m > 0 {
		return fmt.Sprintf("约 %d 小时 %d 分钟", minutes/60, m)
	}
	return fmt.Sprintf("约 %d 小时", minutes/60)
}

// ImportEstimateText is the line before the start.
func ImportEstimateText(seconds float64) string {
	return fmt.Sprintf("预计用时：%s", ImportDurationText(seconds))
}

// Line is the message of a progress event for people: while the bytes of a game import move and the transfer has a
// time left to tell, the message is followed by it ("正在导入 …（5 / 10 MiB），剩余约 3 分钟"). The command line and the
// manager (cards, activity list) both show this one, so the time left is worked out and worded in one place; the
// stages that move no bytes (install, start, estimate) have none.
func (p Progress) Line() string {
	if p.Step == "copy" && p.Remaining > 0 {
		return fmt.Sprintf("%s，剩余%s", p.Message, ImportDurationText(p.Remaining))
	}
	return p.Message
}
