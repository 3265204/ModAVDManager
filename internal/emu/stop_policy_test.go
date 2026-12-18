package emu

import (
	"context"
	"modavd/internal/adb"
	"modavd/internal/emu/shutdown"
	"modavd/internal/logx"
	"time"
)

type stopOps = shutdown.Ops
type gracefulSteps = shutdown.Guest

func runStop(ctx context.Context, log *logx.Logger, i int, f bool, start time.Time, o stopOps) (string, bool, error) {
	return shutdownPolicy().Run(ctx, log, i, f, start, o)
}
func runLaunchingStop(ctx context.Context, log *logx.Logger, i int, w time.Duration, o stopOps) (string, bool, error) {
	return shutdown.RunLaunching(ctx, log, i, w, o)
}
func gracefulShutdown(log *logx.Logger, i int, w time.Duration, g gracefulSteps) string {
	return shutdownPolicy().Graceful(log, i, w, g)
}
func launchingKillTimeout(d time.Duration) time.Duration { return shutdown.LaunchingKillTimeout(d) }
func gracefulWindow(d time.Duration) time.Duration       { return shutdown.GracefulWindow(d) }
func fallbackKillTimeout(d time.Duration) time.Duration  { return shutdown.FallbackKillTimeout(d) }
func shutdownSign(r adb.Result) string                   { return shutdown.ShutdownSign(r) }
