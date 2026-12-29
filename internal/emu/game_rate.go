package emu

import (
	"context"
	"time"

	"modavd/internal/avd"
	"modavd/internal/emu/guesttune"
	"modavd/internal/engine"
	"modavd/internal/errs"
)

// GameRate is the read-only summary exposed to UI clients.
type GameRate = guesttune.GameRate

func supportsGameRate(in *avd.Instance) bool {
	return in != nil && in.Engine == engine.Next && in.Engine.Runtime().Process == engine.LinuxNextProcess && in.Engine.Runtime().Setup == engine.SetupStock
}

func (m *Manager) GameRate(ctx context.Context, i int) (guesttune.GameRate, error) {
	in, err := m.instance(i)
	if err != nil {
		return guesttune.GameRate{}, err
	}
	if !supportsGameRate(in) {
		return guesttune.GameRate{Index: i, State: "unsupported"}, nil
	}
	r, err := m.Root.SnapshotRuntime()
	if err != nil {
		return guesttune.GameRate{}, err
	}
	mgr := m.withRuntime(r)
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if _, running, e := mgr.qemuOf(i); e != nil || !running {
		return guesttune.GameRate{Index: i, State: "unknown"}, nil
	}
	if err = ctx.Err(); err != nil {
		return guesttune.GameRate{}, errs.Wrap(errs.Canceled, err, "Game rate query canceled")
	}
	return mgr.guestTune().ReadGameRate(ctx, i), nil
}
