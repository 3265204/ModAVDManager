package emu

import (
	"context"

	"modavd/internal/emu/contract"
	"modavd/internal/emu/gameimport"
	"modavd/internal/engine"
	"modavd/internal/gamesource"
	"modavd/internal/host"
	"modavd/internal/root"
)

// Thin facade forwarding game import APIs to internal/emu/gameimport.
type (
	ImportGame          = gameimport.ImportGame
	GameImportResult    = gameimport.GameImportResult
	ResourceEntry       = gameimport.ResourceEntry
	ImportApp           = gameimport.ImportApp
	ImportEstimateInput = gameimport.ImportEstimateInput
	ImportEstimate      = gameimport.ImportEstimate
	ImportEstimateGame  = gameimport.ImportEstimateGame
)

func CheckLocalImportData(source gamesource.Source, games []ImportGame) error {
	return gameimport.CheckLocalImportData(source, games)
}

func EstimateImportTime(in ImportEstimateInput) ImportEstimate {
	return gameimport.EstimateImportTime(in)
}

func ImportDurationText(seconds float64) string { return contract.ImportDurationText(seconds) }

func ImportEstimateText(seconds float64) string { return contract.ImportEstimateText(seconds) }

func (m *Manager) gameImporter() *gameimport.Service {
	return &gameimport.Service{
		Root: m.Root,
		Log:  m.Log,
		ADB:  m.ADB,
		WithRuntime: func(r *root.Root) *gameimport.Service {
			return m.withRuntime(r).gameImporter()
		},
		Instance: m.instance,
		ListInstances: func(ctx context.Context) ([]gameimport.InstanceSummary, error) {
			list, err := m.List(ctx)
			if err != nil {
				return nil, err
			}
			out := make([]gameimport.InstanceSummary, 0, len(list.Instances))
			for _, in := range list.Instances {
				out = append(out, gameimport.InstanceSummary{
					Index:   in.Index,
					Engine:  in.Engine,
					Title:   in.Title,
					Running: in.Running,
					Booted:  in.Booted,
					AdbPort: in.Ports.Adb,
				})
			}
			return out, nil
		},
		QemuOf:              m.qemuOf,
		LockGuestForInstall: m.lockGuestForInstall,
		Start: func(ctx context.Context, i int, opt gameimport.BootOptions) (gameimport.StartOutcome, error) {
			res, err := m.Start(ctx, i, StartOptions{Headless: opt.Headless, NoBridge: opt.NoBridge})
			if res == nil {
				return gameimport.StartOutcome{}, err
			}
			return gameimport.StartOutcome{Launched: res.Launched, Qemu: res.qemu, Launcher: res.launcher}, err
		},
		StopExpect: func(ctx context.Context, i int, expect host.Process) error {
			_, err := m.Stop(ctx, i, StopOptions{expect: &expect})
			return err
		},
		ReadInstanceEngine: func(i int, action string) (engine.Kind, error) {
			return readInstanceEngine(m, i, action)
		},
		RequireBootableEngine: requireBootableEngine,
		ReadDataSpace: func(i int) (gameimport.DataSpaceRecord, bool) {
			rec, ok := readDataSpace(m.Root.InstanceMeta(i))
			if !ok {
				return gameimport.DataSpaceRecord{}, false
			}
			return gameimport.DataSpaceRecord{SizeGB: rec.SizeGB, FreeBytes: rec.FreeBytes, At: rec.At}, true
		},
		HostDataBytes: hostDataBytes,
		HostDiskFree:  func(path string) (uint64, error) { return hostDiskFree(path) },
	}
}

func (m *Manager) SourcePlayers(ctx context.Context, target int) ([]gamesource.Player, error) {
	return m.gameImporter().SourcePlayers(ctx, target)
}

func (m *Manager) SourcePackages(ctx context.Context, source gamesource.Source) ([]string, error) {
	return m.gameImporter().SourcePackages(ctx, source)
}

func (m *Manager) SourceApps(ctx context.Context, source gamesource.Source, target int) ([]ImportApp, error) {
	return m.gameImporter().SourceApps(ctx, source, target)
}

func (m *Manager) SourceFiles(ctx context.Context, source gamesource.Source, pkg, sub string, target int) ([]ResourceEntry, error) {
	return m.gameImporter().SourceFiles(ctx, source, pkg, sub, target)
}

func (m *Manager) EndSourceBrowse(ctx context.Context, source gamesource.Source) {
	m.gameImporter().EndSourceBrowse(ctx, source)
}

func (m *Manager) ImportGames(ctx context.Context, target int, source gamesource.Source, games []ImportGame, progress func(Progress)) ([]GameImportResult, error) {
	return m.gameImporter().ImportGames(ctx, target, source, games, progress)
}

func (m *Manager) EstimateImportGames(ctx context.Context, target int, source gamesource.Source, games []ImportEstimateGame) (ImportEstimate, error) {
	return m.gameImporter().EstimateImportGames(ctx, target, source, games)
}
