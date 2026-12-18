//go:build windows

package emu

import (
	emuoverlay "modavd/internal/emu/overlay"
	"modavd/internal/host"
	"modavd/internal/logx"
)

const placeSteady = emuoverlay.PlaceSteady

type overlayRun = emuoverlay.Runner

func newOverlayRun(m *Manager, i int, log *logx.Logger, watch host.Process, round string) *overlayRun {
	return emuoverlay.NewRunner(m.overlayService(), i, log, watch, round)
}
