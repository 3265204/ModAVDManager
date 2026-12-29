package guesttune

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"
)

// GameRate describes the Android display and the default game policy.
// Neither value measures the actual rendering rate of an individual app.
type GameRate struct {
	Index    int     `json:"index"`
	State    string  `json:"state"`
	ActiveHz float64 `json:"active_hz,omitempty"`
}

// This is Android's developer option for the default game cap. Unlike the
// min/peak display settings this debug property resets on every guest boot.
// Do not change the selected display mode, app game mode, or individual limits.
const gameRateProperty = "debug.graphics.game_default_frame_rate.disabled"
const applyGameRate = `sdk=$(getprop ro.build.version.sdk) || exit 1
case "$sdk" in ''|*[!0-9]*) exit 1;; esac
if [ "$sdk" -lt 35 ]; then echo unsupported; exit 0; fi
if [ "$(getprop ` + gameRateProperty + `)" != true ]; then
  setprop ` + gameRateProperty + ` true || exit 1
fi
getprop ` + gameRateProperty

func (m Service) SyncGameRate(ctx context.Context, i int) bool {
	r := m.Shell(ctx, i, applyGameRate, 3*time.Second)
	state := strings.TrimSpace(r.Out)
	if r.Code != 0 || (state != "true" && state != "unsupported") {
		return false
	}
	if m.Log != nil && state == "true" {
		m.Log.Infof("实例 %d 已解除 Android 默认游戏帧率限制，沿用当前显示刷新率，应用仍可自行限帧", i)
	}
	return true
}

// Run only on demand. No display dump in the instance polling loop.
const inspectGameRate = `sdk=$(getprop ro.build.version.sdk) || exit 1
cap=$(getprop ` + gameRateProperty + `) || exit 1
printf '%s:%s\n' "$sdk" "$cap"
dumpsys display | grep -F 'mActiveRenderFrameRate=' || true`

func (m Service) ReadGameRate(ctx context.Context, i int) GameRate {
	result := GameRate{Index: i, State: "unknown"}
	r := m.Shell(ctx, i, inspectGameRate, 3*time.Second)
	if r.Code != 0 {
		return result
	}
	line, display, _ := strings.Cut(strings.TrimSpace(r.Out), "\n")
	version, flag, ok := strings.Cut(strings.TrimSpace(line), ":")
	sdk, err := strconv.Atoi(version)
	if !ok || err != nil || sdk <= 0 {
		return result
	}
	if sdk < 35 {
		result.State = "unsupported"
		return result
	}
	switch flag {
	case "true", "1":
		result.State = "disabled"
	case "false", "0", "":
		result.State = "default"
	}
	// Do not guess the active rate when there are multiple displays.
	if value, found := strings.CutPrefix(strings.TrimSpace(display), "mActiveRenderFrameRate="); found {
		if hz, err := strconv.ParseFloat(value, 64); err == nil && hz >= 1 && hz <= 1001 {
			result.ActiveHz = math.Round(hz*1000) / 1000
		}
	}
	return result
}
