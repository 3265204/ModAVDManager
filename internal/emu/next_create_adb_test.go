package emu

import (
	"strings"
	"testing"
	"time"

	"modavd/internal/adb"
	"modavd/internal/avd"
	"modavd/internal/engine"
)

func TestNextCreateADBScope(t *testing.T) {
	for _, tc := range []struct {
		name string
		opt  StartOptions
		mode bootSetup
		next bool
		play bool
		ksu  string
		want bool
	}{
		{"create launches rooted Play", StartOptions{creating: true}, setupLaunched, true, true, "on", true},
		{"normal start", StartOptions{}, setupLaunched, true, true, "on", false},
		{"adopt", StartOptions{creating: true}, setupAdopted, true, true, "on", false},
		{"owed", StartOptions{creating: true}, setupOwed, true, true, "on", false},
		{"post-install reboot", StartOptions{creating: true, nextRestarted: true}, setupLaunched, true, true, "on", false},
		{"classic", StartOptions{creating: true}, setupLaunched, false, true, "on", false},
		{"non-Play", StartOptions{creating: true}, setupLaunched, true, false, "on", false},
		{"root off", StartOptions{creating: true}, setupLaunched, true, true, "off", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := &avd.Instance{Engine: engine.Classic, Config: avd.NewIni()}
			if tc.next {
				in.Engine = engine.Next
			}
			if tc.play {
				in.Config.Set("image.sysdir.1", "system-images/android-37.0/google_apis_playstore/x86_64")
			}
			if got := nextCreateNeedsADB(tc.opt, tc.mode, in, tc.ksu); got != tc.want {
				t.Fatalf("should probe = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestNextCreateInstallNeverReplayed(t *testing.T) {
	for _, r := range []adb.Result{
		{Out: "Module installed successfully!"},
		{Code: 1, Out: "MODAVD_MODULE_INSTALLED"},
		{Code: -1, Out: "timeout"},
		{Out: "MODAVD_MODULE_INSTALLED\nconnection reset"},
	} {
		installs := 0
		g := guestIO{
			shell: func(cmd string, _ time.Duration) adb.Result {
				if strings.Contains(cmd, "ksud module install") {
					installs++
					return r
				}
				return adb.Result{}
			},
			adb: func(time.Duration, ...string) adb.Result { return adb.Result{} },
		}
		trace := newBootTrace(time.Now(), "fixture", 3)
		trace.EnterRound()
		started, err := installNextModule(g, []byte("daemon"), []byte("module"), trace)
		if !started || err == nil || installs != 1 {
			t.Fatalf("ambiguous install %+v: started=%t err=%v calls=%d", r, started, err, installs)
		}
		seen := trace.Text()
		staged := strings.Index(seen, "phase=kernel-su-module-stage return status=ok")
		failed := strings.Index(seen, "phase=kernel-su-module-install return status=error")
		if staged < 0 || failed < staged || strings.Contains(seen, r.Out) {
			t.Fatalf("unsequenced or unredacted staging/install trace: %s", seen)
		}
	}
}
