package emu

import (
	"strings"
	"testing"

	"modavd/internal/adb"
)

func TestEarlyBootState(t *testing.T) {
	for _, c := range []struct {
		name string
		res  adb.Result
		want bootState
		ok   bool
	}{
		{"booting", adb.Result{Out: "zygote=running booted=\r\n"}, bootState{zygote: true}, true},
		{"booted", adb.Result{Out: "zygote=running booted=1\n"}, bootState{zygote: true, booted: true}, true},
		{"zygote not yet", adb.Result{Out: "zygote= booted=\n"}, bootState{}, true},
		{"zygote restarting", adb.Result{Out: "zygote=restarting booted=\n"}, bootState{}, true},
		{"noise before", adb.Result{Out: "WARNING: linker\nzygote=running booted=\n"}, bootState{zygote: true}, true},
		{"adb failed", adb.Result{Code: 1, Out: "error: device offline"}, bootState{}, false},
		{"no line", adb.Result{Out: "something else\n"}, bootState{}, false},
	} {
		got, ok := earlyBootState(c.res)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: %+v %v, want %+v %v", c.name, got, ok, c.want, c.ok)
		}
	}
	if !strings.Contains(earlyBootProbe, "getprop init.svc.zygote") || !strings.Contains(earlyBootProbe, "getprop sys.boot_completed") {
		t.Errorf("probe %q", earlyBootProbe)
	}
}
