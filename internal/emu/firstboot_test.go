//go:build windows

package emu

import (
	"modavd/internal/emu/guesthome"
	"modavd/internal/emu/guesttune"
	"reflect"
	"testing"

	"modavd/internal/jsonord"
)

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
