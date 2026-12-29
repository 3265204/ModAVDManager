package hostframegen

import (
	"context"
	"runtime"
	"slices"
	"strconv"

	"modavd/internal/hostsuperres"
	"modavd/internal/instsettings"
	"modavd/internal/jsonord"
)

const vulkanBackend = "fsr3.1.6-vulkan"

// LinuxPreference translates the opt-in used by older Linux preview builds.
// A saved Manager setting (including off) always wins. Never edit either file.
func LinuxPreference(meta *jsonord.Obj, dir string) *jsonord.Obj {
	if runtime.GOOS != "linux" || meta.Has(MetaKey) || meta.Has(BackendMetaKey) {
		return meta
	}
	settings, _ := instsettings.Load(dir, func(string) string { return "" })
	if !settings.FrameGeneration || settings.Unreadable() || settings.Invalid(instsettings.KeyFrameGeneration) ||
		settings.Source(instsettings.KeyFrameGeneration) != instsettings.File {
		return meta
	}
	view := jsonord.NewObject().Obj()
	if meta != nil {
		view = meta.Clone()
	}
	view.Set(MetaKey, jsonord.NewBool(true))
	view.Set(BackendMetaKey, jsonord.NewString(FSR))
	return view
}

func linuxProbe(ctx context.Context, exe string, fsr, optical bool) probeResponse {
	var out probeResponse
	if fsr {
		if p := queryCapabilities(ctx, exe); p.Schema == 1 {
			out.Schema = 1
			out.FSR = p.FSR
			out.FSR1 = p.FSR1
		}
	}
	if optical && ctx.Err() == nil {
		if p := queryWindow(ctx, exe, "--host-nvof-capabilities-json"); p.Schema == 1 {
			out.Schema = 1
			out.NVOF = p.NVOF
		}
	}
	return out
}

// Recheck only selected libraries on launch. An explicit backend never silently
// switches to another one after a device change or failed probe.
func linuxOptions(exe string, fresh, fsr, optical bool) ([]string, map[string][]int, []string) {
	backends := []string{}
	options := map[string][]int{}
	targets := []string{}
	m, ok := readMarker(exe)
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || !ok || m.Backend != vulkanBackend {
		return backends, options, targets
	}
	var p probeResponse
	if fresh {
		memo := map[artifact]bool{}
		fsr = fsr && verifyBackendOnce(exe, m, FSR, memo)
		optical = optical && verifyBackendOnce(exe, m, NVOF, memo)
		p = linuxProbe(context.Background(), exe, fsr, optical)
	} else {
		r := capabilitySnapshot(exe, m)
		fsr, optical = r.Verified[FSR], r.Verified[NVOF]
		p = r.Response
	}
	if p.Schema != 1 {
		return backends, options, targets
	}
	if fsr && p.FSR1 {
		targets = []string{"1080p", "1440p", "2160p"}
	}
	if fsr && p.FSR.Available && ValidMultiplier(p.FSR.MaxMultiplier) {
		backends = append(backends, FSR)
		// A legacy FSR plugin reports only the midpoint. Multi-phase output
		// requires a successful window readback test for each build.
		for n := DefaultMultiplier; n <= p.FSR.MaxMultiplier; n++ {
			options[FSR] = append(options[FSR], n)
		}
	}
	if optical && p.NVOF.Available && ValidMultiplier(p.NVOF.MaxMultiplier) {
		backends = append(backends, NVOF)
		for n := DefaultMultiplier; n <= p.NVOF.MaxMultiplier; n++ {
			options[NVOF] = append(options[NVOF], n)
		}
	}
	return backends, options, targets
}

func LinuxOptions(exe string) ([]string, map[string][]int, []string) {
	return linuxOptions(exe, false, true, true)
}

func LinuxEnvironment(env []string, meta *jsonord.Obj, exe string) []string {
	out := hostsuperres.Strip(Strip(env))
	backend := Requested(meta)
	if backend == "auto" {
		backend = FSR
	}
	factor := RequestedMultiplier(meta)
	target := hostsuperres.Requested(meta)
	if backend != FSR && backend != NVOF && target == hostsuperres.Off {
		return out
	}
	_, options, targets := linuxOptions(exe, true, backend == FSR || target != hostsuperres.Off, backend == NVOF)
	if slices.Contains(options[backend], factor) {
		flag := "_FSR=1"
		if backend == NVOF {
			flag = "_NVOF=1"
		}
		out = append(out, envPrefix+"=1", envPrefix+flag, envPrefix+"_MULTIPLIER="+strconv.Itoa(factor))
	}
	if slices.Contains(targets, target) {
		out = append(out, hostsuperres.EnvKey+"="+target)
	}
	return out
}
