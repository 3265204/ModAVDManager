//go:build windows

package emu

import (
	"modavd/internal/emu/guesthome"
	"modavd/internal/emu/guesttune"
	"os"
	"reflect"
	"strings"
	"testing"

	"modavd/internal/jsonord"
	"modavd/internal/logx"
	"modavd/internal/root"
	"modavd/internal/testutil"
)

func TestPyList(t *testing.T) {
	if got := pyList([]string{"基础设置: x", "禁用预装应用: y"}); got != "['基础设置: x', '禁用预装应用: y']" {
		t.Errorf("pyList = %q", got)
	}
	if got := pyList(nil); got != "[]" {
		t.Errorf("empty pyList = %q", got)
	}
	// what Python prints for these strings
	for in, want := range map[string]string{
		"plain":             `'plain'`,
		"it's":              `"it's"`,
		`say "hi"`:          `'say "hi"'`,
		`both ' and "`:      `'both \' and "'`,
		"two\r\nlines\ttab": `'two\r\nlines\ttab'`,
		`back\slash`:        `'back\\slash'`,
		"bell\x07 del\x7f":  `'bell\x07 del\x7f'`,
		"失败: Failure [X]":   `'失败: Failure [X]'`,
	} {
		if got := pyRepr(in); got != want {
			t.Errorf("pyRepr(%q) = %s, want %s", in, got, want)
		}
	}
}

// TestWriteInitMeta: the first-boot result lands in instances.<i> in AUTO-MAS's key order, other keys and instances
// untouched, and initialized reads it back with Python truthiness.
func TestWriteInitMeta(t *testing.T) {
	dir := testutil.TempDir(t)
	r, err := root.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	before := `{"adbServerPort": 20089, "instances": {"1": {"memoryMb": 4096}, "2": {"memoryMb": 6144, "initialized": false, "createdAt": "2026-10-28T10:00:00"}}}`
	if err := os.WriteFile(r.MetadataPath(), []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &Manager{Root: r, Log: logx.Nop()}
	if m.initialized(2) {
		t.Fatal("initialized before the first boot")
	}
	renderer := "GLES: Google (NVIDIA Corporation), Android Emulator OpenGL ES Translator (NVIDIA GeForce RTX 4080/PCIe/SSE2), OpenGL ES 3.0"
	// The classic first boot records no render setting ("" keeps the record as it was).
	if err := m.writeInitMeta(2, true, guesthome.Package, renderer, false, "", nil); err != nil {
		t.Fatal(err)
	}
	if !m.initialized(2) {
		t.Error("not initialized after writeInitMeta")
	}
	meta := r.InstanceMeta(2)
	wantKeys := []string{"memoryMb", "initialized", "createdAt", "initializedAt", "launcher", "renderer",
		"softwareRenderer", "initErrors", "launcherVersionCode"}
	if got := meta.Keys(); !reflect.DeepEqual(got, wantKeys) {
		t.Errorf("keys %q, want %q", got, wantKeys)
	}
	if s, _ := meta.Get("launcher").Str(); s != guesthome.Package {
		t.Errorf("launcher = %q", s)
	}
	if at, _ := meta.Get("initializedAt").Str(); len(at) != len("2026-10-28T15:04:05") || strings.ContainsAny(at, "Z+") {
		t.Errorf("initializedAt = %q", at)
	}
	if items := meta.Get("initErrors").Items(); items == nil || len(items) != 0 {
		t.Errorf("initErrors = %v", items)
	}
	if mem, _ := r.InstanceMeta(1).Get("memoryMb").Int(); mem != 4096 {
		t.Error("another instance changed")
	}

	// failures: initialized stays false, the errors are kept for the next boot's retry
	if err := m.writeInitMeta(2, false, "pixel", "", false, "", []string{"禁用预装应用: x"}); err != nil {
		t.Fatal(err)
	}
	if m.initialized(2) {
		t.Error("initialized despite failures")
	}
	if items := r.InstanceMeta(2).Get("initErrors").Items(); len(items) != 1 {
		t.Errorf("initErrors = %v", items)
	}

	// an instance that has no entry yet gets one
	if err := m.writeInitMeta(3, true, "pixel", "", false, "", nil); err != nil || !m.initialized(3) {
		t.Errorf("new entry: %v", err)
	}

	// ModAVD/ModAVD#612: the new engine's first boot records the render setting the detection was made with, right
	// after softwareRenderer.
	if err := m.writeInitMeta(4, true, "pixel", renderer, true, "software", nil); err != nil {
		t.Fatal(err)
	}
	wantKeys4 := []string{"initialized", "initializedAt", "launcher", "renderer", "softwareRenderer", "gpuMode",
		"initErrors"}
	if got := r.InstanceMeta(4).Keys(); !reflect.DeepEqual(got, wantKeys4) {
		t.Errorf("keys %q, want %q", got, wantKeys4)
	}
	if mode, _ := r.InstanceMeta(4).Get("gpuMode").Str(); mode != "software" {
		t.Errorf("gpuMode = %q", mode)
	}

	// ModAVD/ModAVD#612: a renderer read that gave nothing records nothing. It does not overwrite a good record
	// (the next boot could then never tell it has to read again) ...
	if err := m.writeInitMeta(4, true, "pixel", "", false, "host", nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.InstanceMeta(4).Get("renderer").Str(); got != renderer {
		t.Errorf("an empty read overwrote the renderer: %q", got)
	}
	if mode, _ := r.InstanceMeta(4).Get("gpuMode").Str(); mode != "software" {
		t.Errorf("an empty read overwrote gpuMode: %q", mode)
	}
	// ... and it adds no empty keys to an instance that had none.
	if err := m.writeInitMeta(5, true, "pixel", "", false, "host", nil); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"renderer", "softwareRenderer", "gpuMode"} {
		if r.InstanceMeta(5).Get(key) != nil {
			t.Errorf("an empty read recorded %s", key)
		}
	}
}

func TestJSONTruthy(t *testing.T) {
	for in, want := range map[string]bool{
		"true": true, "false": false, "null": false, "1": true, "0": false, "0.0": false, "-0.5": true, "2e3": true,
		`""`: false, `"no"`: true, "[]": false, "[0]": true, "{}": false, `{"a": 1}`: true,
	} {
		v, err := jsonord.Parse([]byte(in))
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if got := jsonTruthy(v); got != want {
			t.Errorf("jsonTruthy(%s) = %v, want %v", in, got, want)
		}
	}
	if jsonTruthy(nil) {
		t.Error("a missing key is truthy")
	}
}

func TestFirstBootConstants(t *testing.T) {
	masDebloat := []string{
		"com.google.android.googlequicksearchbox", "com.google.android.youtube", "com.google.android.apps.youtube.music",
		"com.google.android.gm", "com.google.android.apps.messaging", "com.google.android.dialer",
		"com.google.android.contacts", "com.google.android.apps.photos", "com.google.android.apps.maps",
		"com.google.android.apps.docs", "com.google.android.calendar", "com.google.android.deskclock",
		"com.google.android.apps.wellbeing", "com.google.android.as", "com.google.android.as.oss",
		"com.google.android.projection.gearhead", "com.google.android.marvin.talkback",
		"com.google.android.apps.restore", "com.google.android.feedback",
		"com.google.android.printservice.recommendation", "com.google.android.markup",
	}
	if !reflect.DeepEqual(guesttune.ClassicPreinstalled(), masDebloat) {
		t.Errorf("debloat list differs from AUTO-MAS DEBLOAT_PACKAGES: %q", guesttune.ClassicPreinstalled())
	}
	if guesthome.HomeComponent != "com.modavd.applist/.MainActivity" || guesthome.LegacyPackage != "de.jrpie.android.launcher" ||
		guesthome.ClassicStockPackage != "com.google.android.apps.nexuslauncher" {
		t.Error("launcher constants changed")
	}
}
