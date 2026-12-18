package emu

import (
	"context"
	"time"

	emudiag "modavd/internal/emu/diag"
)

type (
	bootTrace     = emudiag.BootTrace
	bootSpan      = emudiag.BootSpan
	shutdownTrace = emudiag.ShutdownTrace
)

func newBootTrace(start time.Time, request string, instance int) *bootTrace {
	return emudiag.NewBootTrace(start, request, instance)
}

func newShutdownTrace(started time.Time, origin string) *shutdownTrace {
	return emudiag.NewShutdownTrace(started, origin)
}

type bootTraceKey struct{}

func bootTiming(ctx context.Context) *bootTrace {
	t, _ := ctx.Value(bootTraceKey{}).(*bootTrace)
	return t
}

type shutdownTraceKey struct{}
type stopOriginKey struct{}

func stopOriginFrom(ctx context.Context) string {
	origin, _ := ctx.Value(stopOriginKey{}).(string)
	return origin
}

func shutdownOrigin(opt StopOptions, interruptedCreate bool) string {
	if opt.traceOrigin != "" {
		return opt.traceOrigin
	}
	if interruptedCreate {
		return "cancel-create"
	}
	if opt.creating {
		return "create-other"
	}
	return "ordinary"
}
