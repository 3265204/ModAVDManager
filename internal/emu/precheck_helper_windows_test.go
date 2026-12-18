//go:build windows

package emu

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func checkOK(b bool) *bool { return &b }

// TestVulkanProbeHelperProcess stands in for `modavd __vkprobe` when package emu's Windows
// integration tests exercise Manager.Check.
func TestVulkanProbeHelperProcess(t *testing.T) {
	if os.Getenv("MODAVD_TEST_VKPROBE_CHILD") != "1" {
		t.Skip("helper process only")
	}
	os.Exit(RunVulkanProbe(os.Stdout))
}

// hostHasVulkan mirrors precheck's check so ops_root_test can judge the Vulkan item
// consistently on machines with or without a Vulkan driver.
func hostHasVulkan() bool {
	var buf bytes.Buffer
	RunVulkanProbe(&buf)
	var out struct {
		Loaded  bool  `json:"loaded"`
		Result  int32 `json:"result"`
		Devices []any `json:"devices"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &out); err != nil {
		return true
	}
	return out.Loaded && out.Result == 0 && len(out.Devices) > 0
}
