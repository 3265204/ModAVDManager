package emu

import (
	"bytes"
	"context"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"modavd/internal/instsettings"
	"modavd/internal/logx"
)

type prefetchLogs struct {
	mu   sync.Mutex
	msgs []string
}

func (c *prefetchLogs) sink() logx.Sink {
	return func(_ logx.Level, msg string) {
		c.mu.Lock()
		c.msgs = append(c.msgs, msg)
		c.mu.Unlock()
	}
}

func (c *prefetchLogs) all() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string{}, c.msgs...)
}

func waitLog(t *testing.T, logs *prefetchLogs, sub string) string {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, m := range logs.all() {
			if strings.Contains(m, sub) {
				return m
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no log line with %q in %q", sub, logs.all())
	return ""
}

func elfHeader(class elf.Class, machine elf.Machine, typ elf.Type) []byte {
	var b bytes.Buffer
	b.Write([]byte{0x7f, 'E', 'L', 'F', byte(class), byte(elf.ELFDATA2LSB), byte(elf.EV_CURRENT), 0})
	b.Write(make([]byte, 8))
	le := binary.LittleEndian
	binary.Write(&b, le, uint16(typ))
	binary.Write(&b, le, uint16(machine))
	binary.Write(&b, le, uint32(elf.EV_CURRENT))
	if class == elf.ELFCLASS32 {
		binary.Write(&b, le, [3]uint32{})
		binary.Write(&b, le, uint32(0))
		binary.Write(&b, le, [6]uint16{52})
		return b.Bytes()
	}
	binary.Write(&b, le, [3]uint64{}) // entry, phoff, shoff
	binary.Write(&b, le, uint32(0))   // flags
	binary.Write(&b, le, [6]uint16{64})
	return b.Bytes()
}

func TestNextLaunchPrefetchAfterBoot(t *testing.T) {
	r, _ := portPlanRoot(t)
	logs := &prefetchLogs{}
	m := New(r, logx.New(logs.sink()))
	noQemuProcesses(t)
	inst := nextBootInstance(t, m, CreateRequest{Language: textPtr("preserve"), TimeZone: textPtr("preserve")})
	fakeNextQemu(t)
	fastDebloatWait(t)
	local := filepath.Join(r.RuntimeSDK(), "emulator", "resources", "modavd", "modavd-prefetch")
	writeTestFile(t, local, string(elfHeader(elf.ELFCLASS64, elf.EM_X86_64, elf.ET_DYN)))
	const tool = "/data/local/tmp/modavd-prefetch"
	const script = "su 0 sh " + tool + ".sh "
	// Even a failed trim must leave the completed boot and prefetch intact.
	f := &nextBootFake{discard: 4096, fail: []string{"sm idle-maint run"}}
	m.ADB.Exec = func(ctx context.Context, args []string, stdout, stderr io.Writer) int {
		code := f.exec(ctx, args, stdout, stderr)
		if f.cmds[len(f.cmds)-1] == script+"status" {
			fmt.Fprintln(stdout, "watchers: 42\nboot: replaying com.example.game")
		}
		return code
	}
	settings := instsettings.Defaults()
	run := func(mode bootSetup) {
		t.Helper()
		if _, err := m.afterBoot(context.Background(), inst, settings, mode, "", time.Time{}, "", "com.example.game", &progressor{}); err != nil {
			t.Fatal(err)
		}
	}
	run(setupLaunched)
	for _, cmd := range []string{
		"push " + local + " " + tool + ".new",
		"chmod 755 " + tool + ".new && mv -f " + tool + ".new " + tool,
		script + "daemon com.example.game",
		script + "status",
	} {
		if f.countExact(cmd) != 1 {
			t.Fatalf("want %q once, got %q", cmd, f.cmds)
		}
	}
	waitLog(t, logs, "启动预读: 守护已起（pid 42）；本次开机在后台回放 com.example.game")
	if f.count("sm idle-maint run") != 0 {
		t.Fatalf("the first setup trimmed: %q", f.cmds)
	}

	// The first setup leaves the trim out; the next boot of the initialized
	// instance makes it, still after the prefetch status.
	f.cmds = nil
	run(setupLaunched)
	if f.index(nextDiscardProbe) <= f.index(script+"status") || f.index("sm idle-maint run") <= f.index(nextDiscardProbe) {
		t.Fatalf("want prefetch status before discard probe and trim: %q", f.cmds)
	}
	waitLog(t, logs, "开机后自动回收磁盘空间失败")
	if meta := r.InstanceMeta(inst.Index); !jsonTruthy(meta.Get("initialized")) || !meta.Has(diskTrimAtKey) {
		t.Fatal("failed trim lost initialization or its retry timestamp")
	}

	settings.LaunchPrefetch = false
	run(setupAdopted)
	if f.countExact(script+"off") != 1 || f.count(script+"daemon") != 1 {
		t.Fatalf("disabled prefetch: %q", f.cmds)
	}
}
