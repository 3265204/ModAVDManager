package emu

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"modavd/internal/adb"
	"modavd/internal/errs"
	"modavd/internal/logx"
)

// fakeApp is a fake guest for Manager.Start/LaunchApp integration tests.
type fakeApp struct {
	t        *testing.T
	commands []string
	pmPath   adb.Result
	resolve  adb.Result
	amStart  adb.Result
	pre      *adb.Result
	tops     []string
	probes   int
	probe    func(ctx context.Context, k int) adb.Result
}

func (f *fakeApp) guest() appGuest {
	return appGuest{
		Shell: func(ctx context.Context, command string, _ time.Duration) adb.Result {
			f.commands = append(f.commands, command)
			switch {
			case strings.HasPrefix(command, "pm path "):
				return f.pmPath
			case strings.HasPrefix(command, "cmd package resolve-activity "):
				return f.resolve
			case strings.HasPrefix(command, "am start "):
				return f.amStart
			case strings.HasPrefix(command, `echo "pid: `):
				if f.pre != nil {
					return *f.pre
				}
				return adb.Result{Out: "pid: \r\ntop: topResumedActivity=null\r\n"}
			case command == foregroundTopScript:
				k := f.probes
				f.probes++
				if f.probe != nil {
					return f.probe(ctx, k)
				}
				return adb.Result{Out: f.tops[min(k, len(f.tops)-1)]}
			}
			f.t.Errorf("unexpected command %q", command)
			return adb.Result{Code: 1}
		},
		Timeout: 200 * time.Millisecond,
		Poll:    5 * time.Millisecond,
	}
}

func topOf(component string) string {
	return fmt.Sprintf("top:   topResumedActivity=ActivityRecord{1d5b2a5 u0 %s t5}\r\n", component)
}

func amStarts(f *fakeApp) (n int) {
	for _, c := range f.commands {
		if strings.HasPrefix(c, "am start ") {
			n++
		}
	}
	return n
}

const installed = "package:/data/app/~~x/com.hypergryph.arknights-y/base.apk\r\n"

func TestStartLaunchesAfterTheBoot(t *testing.T) {
	oldBoot, oldGuest := startBootedStep, appGuestOf
	defer func() { startBootedStep, appGuestOf = oldBoot, oldGuest }()
	m := &Manager{Log: logx.Nop()}
	var order []string
	for _, launched := range []bool{true, false} { // booted by this call / running already
		order = nil
		startBootedStep = func(_ *Manager, _ context.Context, _ int, opt StartOptions) (*StartResult, error) {
			if opt.prefetchPackage != "com.example.app" {
				t.Errorf("launch prefetch got %q", opt.prefetchPackage)
			}
			order = append(order, "boot")
			return &StartResult{Launched: launched, Warnings: []string{}}, nil
		}
		f := &fakeApp{t: t, pmPath: adb.Result{Out: installed}, tops: []string{topOf("com.example.app/.Main")}}
		g := f.guest()
		inner := g.Shell
		g.Shell = func(ctx context.Context, c string, d time.Duration) adb.Result {
			if len(order) == 1 {
				order = append(order, "app")
			}
			return inner(ctx, c, d)
		}
		appGuestOf = func(*Manager, int) appGuest { return g }
		res, err := m.Start(context.Background(), 3, StartOptions{Launch: &AppTarget{Package: "com.example.app", Activity: ".Main"}})
		if err != nil || res.Launched != launched || res.App == nil || !res.App.OK || res.App.Component != "com.example.app/.Main" {
			t.Fatalf("launched=%v: %+v, %v", launched, res, err)
		}
		if fmt.Sprint(order) != "[boot app]" {
			t.Errorf("order %v", order)
		}
	}
}

// An app that is not there leaves the start a success.
func TestStartLaunchFailureKeepsTheStart(t *testing.T) {
	oldBoot, oldGuest := startBootedStep, appGuestOf
	defer func() { startBootedStep, appGuestOf = oldBoot, oldGuest }()
	startBootedStep = func(*Manager, context.Context, int, StartOptions) (*StartResult, error) {
		return &StartResult{Launched: true}, nil
	}
	f := &fakeApp{t: t, pmPath: adb.Result{Code: 1}}
	appGuestOf = func(*Manager, int) appGuest { return f.guest() }
	res, err := (&Manager{Log: logx.Nop()}).Start(context.Background(), 3, StartOptions{Launch: &AppTarget{Package: "com.example.missing"}})
	if err != nil || !res.Launched || res.App == nil || res.App.OK || res.App.Code != errs.AppNotInstalled {
		t.Fatalf("%+v, %v", res, err)
	}
}

// A bad name stops the call before anything is booted; a boot that fails has no app result.
func TestStartLaunchChecksBeforeBooting(t *testing.T) {
	oldBoot := startBootedStep
	defer func() { startBootedStep = oldBoot }()
	booted := 0
	startBootedStep = func(*Manager, context.Context, int, StartOptions) (*StartResult, error) {
		booted++
		return nil, errs.New(errs.LaunchFailed, "qemu exited")
	}
	m := &Manager{Log: logx.Nop()}
	if _, err := m.Start(context.Background(), 3, StartOptions{Launch: &AppTarget{Package: "com.x;reboot"}}); errs.CodeOf(err) != errs.InvalidArgument || booted != 0 {
		t.Fatalf("bad name: %v, boots %d", err, booted)
	}
	if _, err := m.Start(context.Background(), 3, StartOptions{Launch: &AppTarget{Package: "com.example.app", Activity: ".A$B"}}); errs.CodeOf(err) != errs.InvalidArgument || booted != 0 {
		t.Fatalf("bad activity: %v, boots %d", err, booted)
	}
	res, err := m.Start(context.Background(), 3, StartOptions{Launch: &AppTarget{Package: "com.example.app"}})
	if errs.CodeOf(err) != errs.LaunchFailed || res != nil || booted != 1 {
		t.Fatalf("failed boot: %+v, %v", res, err)
	}
}
