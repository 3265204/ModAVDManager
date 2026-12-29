package guesttune

import (
	"context"
	"strings"
	"testing"
	"time"

	"modavd/internal/adb"
)

func TestDefaultGameRatePolicy(t *testing.T) {
	for _, tc := range []struct {
		reply string
		code  int
		ok    bool
	}{
		{"true\r\n", 0, true}, {"unsupported", 0, true}, {"", 0, false}, {"true", 1, false}, {"false", 0, false},
	} {
		svc := Service{Shell: func(ctx context.Context, i int, cmd string, timeout time.Duration) adb.Result {
			if i != 2 || !strings.Contains(cmd, "setprop debug.graphics.game_default_frame_rate.disabled true") || !strings.HasSuffix(cmd, "getprop "+gameRateProperty) || strings.Contains(cmd, "settings ") || strings.Contains(cmd, "persist.") {
				t.Fatal(i, cmd)
			}
			return adb.Result{Code: tc.code, Out: tc.reply}
		}}
		if got := svc.SyncGameRate(t.Context(), 2); got != tc.ok {
			t.Fatalf("reply %q, code %d got %t", tc.reply, tc.code, got)
		}
	}
}
func TestGameRateReadback(t *testing.T) {
	for _, tc := range []struct {
		out   string
		code  int
		state string
		hz    float64
	}{
		{"37:true\r\n    mActiveRenderFrameRate=165.0\r\n", 0, "disabled", 165},
		{"37:1\nmActiveRenderFrameRate=60.000004", 0, "disabled", 60},
		{"37:false\nmActiveRenderFrameRate=143.913", 0, "default", 143.913},
		{"37:\nmActiveRenderFrameRate=55", 0, "default", 55},
		{"37:true\nmActiveRenderFrameRate=165\nmActiveRenderFrameRate=60", 0, "disabled", 0},
		{"37:true\nmActiveRenderFrameRate=NaN", 0, "disabled", 0},
		{"37:true", 1, "unknown", 0}, {"34:true", 0, "unsupported", 0}, {"37:garbage", 0, "unknown", 0}, {"", 0, "unknown", 0},
	} {
		svc := Service{Shell: func(ctx context.Context, i int, cmd string, timeout time.Duration) adb.Result {
			if strings.Contains(cmd, "setprop") || strings.Contains(cmd, "settings ") || i != 4 {
				t.Fatal(cmd)
			}
			return adb.Result{Code: tc.code, Out: tc.out}
		}}
		got := svc.ReadGameRate(t.Context(), 4)
		if got.Index != 4 || got.State != tc.state || got.ActiveHz != tc.hz {
			t.Errorf("%q: %+v", tc.out, got)
		}
	}
}
