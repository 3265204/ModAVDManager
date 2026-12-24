// Copyright 2026 jinghero. SPDX-License-Identifier: AGPL-3.0-or-later
package gamesource

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"modavd/internal/errs"
)

func TestManualInstall(t *testing.T) {
	t.Setenv("ProgramFiles", "")
	t.Setenv("SystemDrive", "")
	saved := mumuRecords
	t.Cleanup(func() { mumuRecords = saved })
	mumuRecords = func() []mumuRecord { t.Fatal("manual lookup read the registry"); return nil }
	unexpected := func() (string, error) { t.Fatal("unexpected data picker"); return "", nil }
	for _, sub := range []string{"nx_main", "shell"} {
		dir := filepath.Join(t.TempDir(), "自定义 MuMu")
		exe := filepath.Join(dir, sub, "MuMuManager.exe")
		if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, nil, 0600); err != nil {
			t.Fatal(err)
		}
		m, err := FromFolder(dir, unexpected)
		if err != nil {
			t.Fatal(err)
		}
		same, err := FromFolder(filepath.Dir(exe), unexpected)
		if err != nil || same.ID() != m.ID() || m.ID() != mumuInstallations([]mumuRecord{{dir, "registered"}})[0].id() {
			t.Fatalf("inconsistent installation ID: %v", err)
		}
		m.install.run = func(_ context.Context, args ...string) ([]byte, error) {
			if strings.Join(args, " ") != "info -v all" {
				t.Fatalf("unexpected vendor command %v", args)
			}
			return []byte(mumuReadyDict), nil
		}
		s := Source{Kind: "mumu", Install: m.ID(), Manual: m}
		for _, fn := range []func(context.Context, Source) (Player, error){Ready, Connect} {
			if p, err := fn(t.Context(), s); err != nil || p.Install != m.ID() || p.Port != 16384 {
				t.Fatalf("manual source: %+v, %v", p, err)
			}
		}
		s.Install = "another"
		if _, err := locate(s); errs.CodeOf(err) != errs.InvalidArgument {
			t.Fatalf("wrong ID accepted: %v", err)
		}
		if err := os.WriteFile(exe, []byte("changed"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := same.install.list(t.Context()); errs.CodeOf(err) != errs.NotFound {
			t.Fatalf("changed program: %v", err)
		}
	}
}

func TestManualLDPlayerData(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "LDPlayer14")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ldconsole.exe"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	m, err := FromFolder(dir, func() (string, error) { return data, nil })
	if err != nil || m.install.data != data || m.install.edition != ldPlayer14Edition {
		t.Fatalf("separate data: %+v, %v", m, err)
	}
	m.install.run = func(_ context.Context, args ...string) ([]byte, error) {
		if strings.Join(args, " ") != "list2" {
			t.Fatalf("unexpected vendor command %v", args)
		}
		return []byte("0,Source,0,0,0,-1,-1"), nil
	}
	rows, err := m.List(t.Context())
	if err != nil || len(rows) != 1 || rows[0].Install != m.ID() || rows[0].Kind != "ldplayer" {
		t.Fatalf("manual LDPlayer: %+v, %v", rows, err)
	}
	defaultData := filepath.Join(dir, "vms")
	if err := os.Mkdir(defaultData, 0700); err != nil {
		t.Fatal(err)
	}
	local, err := FromFolder(dir, func() (string, error) { t.Fatal("unexpected picker"); return "", nil })
	if err != nil || !strings.EqualFold(local.install.data, defaultData) || local.ID() == m.ID() {
		t.Fatalf("local data: %+v, %v", local, err)
	}
	if _, err := FromFolder(filepath.Dir(dir), nil); errs.CodeOf(err) != errs.NotFound {
		t.Fatalf("unexpected recursive discovery: %v", err)
	}
}
