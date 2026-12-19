// Copyright 2026 3265204

package hostlaunch

import (
	"runtime"
	"slices"
	"testing"
)

func TestClassicLinuxGPUOptions(t *testing.T) {
	for _, headless := range []bool{false, true} {
		args := func(queues, compose string) []string {
			t.Setenv("MODAVD_LINUX_HOST_QUEUES", queues)
			t.Setenv("MODAVD_LINUX_ASYNC_COMPOSE", compose)
			return ClassicArgs("check", 27100, 4096, ArgsOptions{Headless: headless}, "-cpu", "host")
		}
		base := args("", "")
		if slices.Contains(base, "-VulkanVirtualQueue") || slices.Contains(base, "AsyncComposeSupport") {
			t.Fatalf("unexpected default GPU override in %q", base)
		}
		at := slices.Index(base, "VulkanBatchedDescriptorSetUpdate") - 1
		if at < 0 || slices.Index(base, "-qemu") < at {
			t.Fatalf("missing Classic feature block in %q", base)
		}
		for _, tc := range []struct {
			queues, compose string
			features        []string
		}{
			{"0", "true", nil},
			{"1", "", []string{"-feature", "-VulkanVirtualQueue"}},
			{"", "1", []string{"-feature", "AsyncComposeSupport"}},
			{"1", "1", []string{"-feature", "-VulkanVirtualQueue", "-feature", "AsyncComposeSupport"}},
		} {
			want := slices.Clone(base)
			if runtime.GOOS == "linux" && runtime.GOARCH == "amd64" {
				want = slices.Insert(want, at, tc.features...)
			}
			if got := args(tc.queues, tc.compose); !slices.Equal(got, want) {
				t.Fatalf("queues=%q compose=%q headless=%t got %q want %q", tc.queues, tc.compose, headless, got, want)
			}
		}
	}
}
