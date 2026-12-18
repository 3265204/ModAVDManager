package entry

import (
	"bytes"
	"strings"
	"testing"

	"modavd/internal/emu"
)

func TestRouteHiddenIgnoresNormalCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	for _, args := range [][]string{nil, {"version"}, {"--root", "/tmp/root", "list"}} {
		if handled, code := RouteHidden(args, &out, &errOut); handled || code != 0 {
			t.Fatalf("RouteHidden(%q) = (%v, %d), want (false, 0)", args, handled, code)
		}
	}
}

func TestRouteHiddenHandlesHelperArguments(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{emu.SaveUserOrientationArg}, 2},
		{[]string{emu.BootWatchArg, "--json"}, 2},
		{[]string{emu.LogcatCaptureArg}, 2},
		{[]string{emu.DiagnosticArchiveArg}, 2},
	} {
		var out, errOut bytes.Buffer
		handled, code := RouteHidden(tc.args, &out, &errOut)
		if !handled || code != tc.want {
			t.Fatalf("RouteHidden(%q) = (%v, %d), want (true, %d); stdout=%q stderr=%q",
				tc.args, handled, code, tc.want, out.String(), errOut.String())
		}
	}
}

func TestRouteHiddenBootWatchKeepsJSONError(t *testing.T) {
	var out, errOut bytes.Buffer
	code := 0
	var handled bool
	handled, code = RouteHidden([]string{emu.BootWatchArg, "--json"}, &out, &errOut)
	if !handled || code != 2 || out.Len() != 0 || !strings.Contains(errOut.String(), `"level":"error"`) ||
		!strings.Contains(errOut.String(), "开机守护的参数不对") {
		t.Fatalf("handled=%v code=%d stdout=%q stderr=%q", handled, code, out.String(), errOut.String())
	}
}
