package hostframegen

import (
	"context"
	"runtime"
	"slices"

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

// Both features use the same Vulkan library. A successful spatial probe
// does not imply support for optical flow or any particular multiplier.
func vulkanCapabilities(exe string, fresh bool) (bool, []string) {
	empty := []string{}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return false, empty
	}
	m, ok := readMarker(exe)
	if !ok || m.Backend != vulkanBackend {
		return false, empty
	}
	var response probeResponse
	if fresh {
		if !verifyBackend(exe, m, FSR) {
			return false, empty
		}
		response = queryCapabilities(context.Background(), exe)
	} else {
		r := capabilitySnapshot(exe, m)
		if !r.Verified[FSR] {
			return false, empty
		}
		response = r.Response
	}
	if response.Schema != 1 {
		return false, empty
	}
	if response.FSR1 {
		empty = []string{"1080p", "1440p", "2160p"}
	}
	return response.FSR.Available && response.FSR.MaxMultiplier == DefaultMultiplier, empty
}

func LinuxOptions(exe string) ([]string, map[string][]int, []string) {
	ok, targets := vulkanCapabilities(exe, false)
	if !ok {
		return []string{}, map[string][]int{}, targets
	}
	return []string{FSR}, map[string][]int{FSR: {DefaultMultiplier}}, targets
}

func LinuxEnvironment(env []string, meta *jsonord.Obj, exe string) []string {
	out := hostsuperres.Strip(Strip(env))
	requested := Requested(meta)
	fg := (requested == FSR || requested == "auto") && RequestedMultiplier(meta) == DefaultMultiplier
	target := hostsuperres.Requested(meta)
	if !fg && target == hostsuperres.Off {
		return out
	}
	available, targets := vulkanCapabilities(exe, true)
	if fg && available {
		out = append(out, envPrefix+"=1", envPrefix+"_FSR=1", envPrefix+"_MULTIPLIER=2")
	}
	if slices.Contains(targets, target) {
		out = append(out, hostsuperres.EnvKey+"="+target)
	}
	return out
}
