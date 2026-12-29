package emu

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"modavd/internal/avd"
	"modavd/internal/emu/window"
	"modavd/internal/errs"
	"modavd/internal/hostframegen"
	"modavd/internal/instsettings"
)

func TestLinuxVulkanDisplay(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	m := bootTestManager(t)
	i := 1
	if _, err := m.Create(t.Context(), CreateRequest{Index: &i, filesOnly: true}); err != nil {
		t.Fatal(err)
	}
	layout := m.Root.WindowProgramLayout()
	lib := filepath.Join(layout.Dir, "lib64", "libmodavd-fsr.so")
	if err := os.MkdirAll(filepath.Dir(lib), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	probe := "#!/bin/sh\n[ \"$1\" = --host-fg-capabilities-json ] || exit 1\nprintf '%s\\n' '{\"schema\":1,\"fsr\":{\"available\":true,\"max_multiplier\":2},\"fsr1\":true}'\n"
	write(layout.Exe(), probe)
	write(lib, "plugin")
	write(filepath.Join(layout.Dir, hostframegen.MarkerName), fmt.Sprintf(`{"schema":1,"feature":"host-frame-generation","backend":"fsr3.1.6-vulkan","sha256":"%x","fsr_vulkan_sha256":"%x"}`, sha256.Sum256([]byte(probe)), sha256.Sum256([]byte("plugin"))))
	in, err := m.instance(i)
	if err != nil {
		t.Fatal(err)
	}
	ini := avd.ConfigPath(m.Root, i)
	before, err := os.ReadFile(ini)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := m.instanceConfig(in)
	if cfg.HostFrameGeneration || !slices.Equal(cfg.HostFrameGenerationBackends, []string{"fsr"}) ||
		!slices.Equal(cfg.HostFrameGenerationMultipliersByBackend["fsr"], []int{2}) ||
		!slices.Equal(cfg.HostSuperResolutionTargets, []string{"1080p", "1440p", "2160p"}) {
		t.Fatalf("options: %+v", cfg)
	}
	for _, v := range []string{"dlss", "xess"} {
		if _, err := m.Update(t.Context(), i, UpdateRequest{HostFrameGenerationBackend: &v}); errs.CodeOf(err) != errs.Unsupported {
			t.Fatalf("%s accepted: %v", v, err)
		}
	}
	fsr, off, sr := "fsr", "off", "1440p"
	two, six := 2, 6
	if _, err := m.Update(t.Context(), i, UpdateRequest{HostFrameGenerationBackend: &fsr, HostFrameGenerationMultiplier: &six, HostSuperResolution: &sr}); errs.CodeOf(err) != errs.Unsupported {
		t.Fatalf("6x: %v", err)
	}
	if hostframegen.Enabled(m.Root.InstanceMeta(i)) {
		t.Fatal("rejected update wrote metadata")
	}
	write(instsettings.Path(in.Dir), "[host]\nframe_generation = true\n")
	cfg, _ = m.instanceConfig(in)
	if cfg.HostFrameGenerationBackend != "fsr" || !cfg.HostFrameGeneration {
		t.Fatal("lost legacy preference")
	}
	proc := window.NewProc(window.Dependencies{Root: m.Root, EngineEnv: func(int) ([]string, error) {
		return []string{"MODAVD_HOST_FRAME_GENERATION_DLSS=1", "MODAVD_HOST_SUPER_RESOLUTION=2160p"}, nil
	}}, window.ProcessOps{}, 0, 0)
	check := func(fg, sr bool) {
		t.Helper()
		env, _, err := proc.Environment(i)
		if err != nil || slices.Contains(env, "MODAVD_HOST_FRAME_GENERATION_DLSS=1") || slices.Contains(env, "MODAVD_HOST_SUPER_RESOLUTION=2160p") ||
			slices.Contains(env, "MODAVD_HOST_FRAME_GENERATION_FSR=1") != fg ||
			slices.Contains(env, "MODAVD_HOST_FRAME_GENERATION_MULTIPLIER=2") != fg || slices.Contains(env, "MODAVD_HOST_SUPER_RESOLUTION=1440p") != sr {
			t.Fatalf("window environment %v %v", env, err)
		}
	}
	update := func(req UpdateRequest) {
		t.Helper()
		if _, err := m.Update(t.Context(), i, req); err != nil {
			t.Fatal(err)
		}
	}
	check(true, false)
	update(UpdateRequest{HostFrameGenerationBackend: &off, HostSuperResolution: &sr})
	check(false, true)
	update(UpdateRequest{HostFrameGenerationBackend: &fsr, HostFrameGenerationMultiplier: &two})
	check(true, true)
	after, err := os.ReadFile(ini)
	if err != nil || string(before) != string(after) {
		t.Fatal("changed guest configuration")
	}
	write(lib, "changed")
	check(false, false)
	cfg, _ = m.instanceConfig(in)
	if cfg.HostFrameGenerationAvailable || cfg.HostSuperResolutionAvailable {
		t.Fatal("stale receipt")
	}
	update(UpdateRequest{HostFrameGenerationBackend: &off, HostSuperResolution: &off})
	write(lib, "plugin")
	check(false, false)
	// The optical flow module is optional. One broken plugin cannot hide the
	// other backend or cause it to be selected in place of an explicit setting.
	optical := filepath.Join(layout.Dir, "lib64", "libmodavd-nvof.so")
	write(optical, "optical")
	both := "#!/bin/sh\nif [ \"$1\" = --host-nvof-capabilities-json ]; then\nprintf '%s\\n' '{\"schema\":1,\"nvof\":{\"available\":true,\"max_multiplier\":6}}'\nexit 0\nfi\n" + probe
	write(layout.Exe(), both)
	write(filepath.Join(layout.Dir, hostframegen.MarkerName), fmt.Sprintf(`{"schema":1,"feature":"host-frame-generation","backend":"fsr3.1.6-vulkan","sha256":"%x","fsr_vulkan_sha256":"%x","nvof_sha256":"%x"}`, sha256.Sum256([]byte(both)), sha256.Sum256([]byte("plugin")), sha256.Sum256([]byte("optical"))))
	cfg, _ = m.instanceConfig(in)
	if !slices.Equal(cfg.HostFrameGenerationBackends, []string{"fsr", "nvof"}) ||
		!slices.Equal(cfg.HostFrameGenerationMultipliersByBackend["nvof"], []int{2, 3, 4, 5, 6}) {
		t.Fatalf("missing optical flow caps %+v", cfg)
	}
	nvof := "nvof"
	update(UpdateRequest{HostFrameGenerationBackend: &nvof, HostFrameGenerationMultiplier: &six, HostSuperResolution: &sr})
	checkOptical := func(active, scaled bool) {
		t.Helper()
		env, _, err := proc.Environment(i)
		if err != nil || slices.Contains(env, "MODAVD_HOST_FRAME_GENERATION_FSR=1") ||
			slices.Contains(env, "MODAVD_HOST_FRAME_GENERATION_NVOF=1") != active ||
			slices.Contains(env, "MODAVD_HOST_FRAME_GENERATION_MULTIPLIER=6") != active ||
			slices.Contains(env, "MODAVD_HOST_SUPER_RESOLUTION=1440p") != scaled {
			t.Fatalf("optical env %v %v", env, err)
		}
	}
	checkOptical(true, true)
	write(lib, "wrong Vulkan plugin")
	checkOptical(true, false)
	write(lib, "plugin")
	write(optical, "wrong optical flow plugin")
	checkOptical(false, true)
	cfg, _ = m.instanceConfig(in)
	if !slices.Equal(cfg.HostFrameGenerationBackends, []string{"fsr"}) || cfg.HostFrameGenerationBackend != "nvof" {
		t.Fatalf("explicit optical flow preference changed %+v", cfg)
	}
	write(optical, "optical")
	update(UpdateRequest{HostFrameGenerationBackend: &fsr, HostFrameGenerationMultiplier: &two})
	check(true, true)
	// The fixture above intentionally exposes the legacy, fixed 2x path.
	extended := strings.Replace(both, `"max_multiplier":2`, `"max_multiplier":6`, 1)
	write(layout.Exe(), extended)
	write(filepath.Join(layout.Dir, hostframegen.MarkerName), fmt.Sprintf(`{"schema":1,"feature":"host-frame-generation","backend":"fsr3.1.6-vulkan","sha256":"%x","fsr_vulkan_sha256":"%x","nvof_sha256":"%x"}`, sha256.Sum256([]byte(extended)), sha256.Sum256([]byte("plugin")), sha256.Sum256([]byte("optical"))))
	cfg, _ = m.instanceConfig(in)
	if !slices.Equal(cfg.HostFrameGenerationMultipliersByBackend["fsr"], []int{2, 3, 4, 5, 6}) {
		t.Fatalf("multi-phase FSR caps %+v", cfg)
	}
	update(UpdateRequest{HostFrameGenerationBackend: &fsr, HostFrameGenerationMultiplier: &six})
	env, _, err := proc.Environment(i)
	if err != nil || !slices.Contains(env, "MODAVD_HOST_FRAME_GENERATION_FSR=1") ||
		!slices.Contains(env, "MODAVD_HOST_FRAME_GENERATION_MULTIPLIER=6") ||
		slices.Contains(env, "MODAVD_HOST_FRAME_GENERATION_NVOF=1") {
		t.Fatalf("wrong multi-phase environment %v %v", env, err)
	}
}
