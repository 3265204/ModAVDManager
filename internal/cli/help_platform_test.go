package cli

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
)

func TestReportHelpMentionsPlatformSupport(t *testing.T) {
	reportCfg := entryOf(findCommand("report-config"))
	if strings.Contains(reportCfg.Details, "目前只支持 Windows") {
		t.Fatalf("report-config details still says Windows only: %s", reportCfg.Details)
	}
	for _, want := range []string{"Windows", "Apple Silicon macOS", "Linux 暂不支持"} {
		if !strings.Contains(reportCfg.Details, want) {
			t.Errorf("report-config details missing %q: %s", want, reportCfg.Details)
		}
	}

	collectInfo := entryOf(findCommand("collect-info"))
	if strings.Contains(collectInfo.Details, "目前只支持 Windows") {
		t.Fatalf("collect-info details still says Windows only: %s", collectInfo.Details)
	}
	for _, want := range []string{"Windows", "Apple Silicon macOS", "Linux 暂不支持", "--bugreport 仅支持 Windows", "Finder"} {
		if !strings.Contains(collectInfo.Details, want) {
			t.Errorf("collect-info details missing %q: %s", want, collectInfo.Details)
		}
	}
	var foundBugReport, foundNoExplorer, foundStageDir bool
	for _, opt := range collectInfo.Options {
		flagName, _, _ := strings.Cut(opt.Flag, " ")
		switch flagName {
		case "--bugreport":
			foundBugReport = true
			if !strings.Contains(opt.Help, "仅 Windows") {
				t.Errorf("--bugreport help should state Windows only: %s", opt.Help)
			}
		case "--no-explorer":
			foundNoExplorer = true
			if !strings.Contains(opt.Help, "Finder") {
				t.Errorf("--no-explorer help should mention Finder: %s", opt.Help)
			}
		case "--stage-dir":
			foundStageDir = true
			if strings.Contains(opt.Help, "%TEMP%") {
				t.Errorf("--stage-dir help should avoid Windows-only %%TEMP%%: %s", opt.Help)
			}
		}
	}
	if !foundBugReport || !foundNoExplorer || !foundStageDir {
		t.Fatalf("missing expected collect-info options: bugreport=%v no-explorer=%v stage-dir=%v",
			foundBugReport, foundNoExplorer, foundStageDir)
	}
}

func TestComponentsFetchKernelSUMutualExclusionAndHelp(t *testing.T) {
	cmd := findCommand("components")
	if strings.Contains(cmd.args, "[--kernelsu]") {
		t.Fatalf("components usage merges --kernelsu with other fetch options: %s", cmd.args)
	}
	switch {
	case runtime.GOOS == "windows" && runtime.GOARCH == "amd64":
		if !strings.Contains(cmd.args, "| fetch --kernelsu |") {
			t.Fatalf("Windows components usage missing standalone fetch --kernelsu: %s", cmd.args)
		}
	case runtime.GOOS == "darwin" && runtime.GOARCH == "arm64":
		if strings.Contains(cmd.args, "--kernelsu") || strings.Contains(cmd.args, "import-ksu") || strings.Contains(cmd.args, "prune-legacy") {
			t.Fatalf("macOS components usage shows Windows-only KernelSU/legacy entries: %s", cmd.args)
		}
	default:
		if strings.Contains(cmd.args, "--kernelsu") || strings.Contains(cmd.args, "import-ksu") || strings.Contains(cmd.args, "prune-legacy") {
			t.Fatalf("other-platform components usage shows Windows-only entries: %s", cmd.args)
		}
	}

	for _, args := range [][]string{
		{"components", "fetch", "--engine", "next", "--kernelsu"},
		{"components", "fetch", "--kernelsu", "--accept-license"},
	} {
		var stdout, stderr bytes.Buffer
		code := run(t.Context(), args, strings.NewReader(""), &stdout, &stderr, defaultDeps())
		if code != 2 || !strings.Contains(stderr.String(), "--kernelsu 单独下载，不能与其他 fetch 选项一起使用") {
			t.Errorf("%v: code=%d stderr=%q", args, code, stderr.String())
		}
	}
}
