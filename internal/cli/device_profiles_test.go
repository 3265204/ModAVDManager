package cli

import (
	"testing"

	"modavd/internal/avd"
)

func TestDeviceProfileCLI(t *testing.T) {
	if _, err := parseArgs([]string{"device-options", "2", "--json"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{avd.DefaultDeviceProfile, "oneplus-15", avd.OnePlus15SoCProfile} {
		inv, err := parseArgs([]string{"set", "2", "--device-profile=" + id})
		if err != nil {
			t.Fatal(err)
		}
		req, err := buildUpdateRequest(inv)
		if err != nil || req.DeviceProfile == nil || *req.DeviceProfile != id || req.FPS != nil || req.HostFrameGeneration != nil || req.CPU != nil {
			t.Fatalf("unexpected profile request: %+v, %v", req, err)
		}
	}
}
