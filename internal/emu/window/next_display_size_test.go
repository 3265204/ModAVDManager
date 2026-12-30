package window

import (
	"os"
	"path/filepath"
	"testing"

	"modavd/internal/avd"
)

func TestNextDisplayLimits(t *testing.T) {
	in := &avd.Instance{Config: avd.NewIni(), Dir: t.TempDir()}
	for _, tc := range []struct {
		w, h string
		ok   bool
	}{
		{"2400", "1080", true}, {"1920", "1200", true}, {"2304", "1296", false},
		{"900", "2560", false}, {"2560", "1440", false},
	} {
		in.Config.Set("hw.lcd.width", tc.w)
		in.Config.Set("hw.lcd.height", tc.h)
		if err := CheckNextDisplay(in, false); (err == nil) != tc.ok {
			t.Errorf("%sx%s: %v", tc.w, tc.h, err)
		}
	}
	if err := os.WriteFile(filepath.Join(in.Dir, "hardware-qemu.ini"), []byte("hw.lcd.width=1600\nhw.lcd.height=900\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := CheckNextDisplay(in, true); err != nil {
		t.Fatal(err)
	}
}
