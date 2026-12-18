package emu

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"

	"modavd/internal/adb"
	"modavd/internal/emu/bootprogress"
	"modavd/internal/emu/contract"
	"modavd/internal/logx"
	"modavd/internal/root"
	"modavd/internal/testutil"
)

// bootTestManager is a manager on a temporary root (nothing of it is ever started).
func bootTestManager(t *testing.T) *Manager {
	t.Helper()
	r, err := root.New(testutil.TempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(r.AvdHome(), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Manager{Root: r, Log: logx.Nop(), ADB: adb.New(r, logx.Nop())}
}

func TestRemoveLockFilesClearsBootHistory(t *testing.T) {
	m := bootTestManager(t)
	store := m.bootProgressStore()
	if err := store.RecordSeconds(3, 20); err != nil {
		t.Fatal(err)
	}
	m.removeLockFiles(3)
	if _, err := os.Stat(store.HistoryPath(3)); !os.IsNotExist(err) {
		t.Errorf("history left after delete: %v", err)
	}
}

// TestProgressorPublishes: what a start sends is what it publishes for the boot screen and status, the same values in
// the same order, also with no caller listening; the published bar only grows and is below the total until done.
func TestProgressorPublishes(t *testing.T) {
	type ev struct {
		step string
		done int
	}
	var sent, pub []ev
	p := &progressor{fn: func(pr Progress) { sent = append(sent, ev{pr.Step, pr.Done}) },
		pub: func(step string, done int) { pub = append(pub, ev{step, done}) }}
	p.emit("launch", "a", progressLaunch)
	p.emit("boot", "b", bootprogress.WaitDone(5*time.Second, 20*time.Second))
	p.emit("boot", "c", 10) // lower than before
	p.emit("boot", "d", progressBooted)
	p.emit("tune", "e", progressTotal+3)
	p.emit("done", "f", progressTotal)
	if len(pub) != len(sent) || len(pub) != 6 {
		t.Fatalf("published %v, sent %v", pub, sent)
	}
	for k := range pub {
		if pub[k] != sent[k] {
			t.Errorf("#%d published %v, sent %v", k, pub[k], sent[k])
		}
		if k > 0 && pub[k].done <= pub[k-1].done {
			t.Errorf("#%d went back: %v", k, pub)
		}
		if k < len(pub)-1 && pub[k].done >= progressTotal {
			t.Errorf("#%d at the total before done: %v", k, pub)
		}
	}

	// no caller (the CLI's start): published all the same
	pub = nil
	q := &progressor{pub: func(step string, done int) { pub = append(pub, ev{step, done}) }}
	q.emit("launch", "a", progressLaunch)
	q.emit("boot", "b", progressLaunch)
	if len(pub) != 2 || pub[0].done != progressLaunch || pub[1].done != progressLaunch+1 {
		t.Errorf("published without a caller: %v", pub)
	}
}

// TestBootProgressFile: the bar a start published is read back with its round; status believes it only while a start
// holds the instance, and the execution bridge's task speaks for it while it runs.
func TestBootProgressFile(t *testing.T) {
	m := bootTestManager(t)
	if _, ok := m.bootProgressStore().Read(2); ok {
		t.Fatal("a missing bar was read")
	}
	if got := m.startBar(2, true); got != 0 {
		t.Fatalf("no bar: %d", got)
	}
	m.publishBootProgress(2, "r1", "boot", 345)
	got, ok := m.bootProgressStore().Read(2)
	if !ok || got != (contract.BootProgressSnapshot{Round: "r1", Step: "boot", Done: 345}) {
		t.Fatalf("read %+v %v", got, ok)
	}
	if bar := m.startBar(2, true); bar != 345 {
		t.Errorf("held: %d, want 345", bar)
	}
	if bar := m.startBar(2, false); bar != 0 {
		t.Errorf("no start holds it (a killed start left it): %d, want 0", bar)
	}
	m.clearBootProgress(2)
	if _, ok := m.bootProgressStore().Read(2); ok {
		t.Error("cleared bar still read")
	}
	m.clearBootProgress(2) // nothing to clear: no error
}

func TestProgressorBootCompletionIsNotProgressPercent(t *testing.T) {
	var got []Progress
	p := &progressor{fn: func(event Progress) { got = append(got, event) }}
	for range 3 {
		p.emit("boot", "waiting", progressBooted-1)
	}
	p.emitBootComplete("booted")
	if len(got) != 4 {
		t.Fatalf("got %d progress events, want 4", len(got))
	}
	for i, event := range got {
		if event.Done != progressBooted-1+i || event.BootComplete != (i == 3) {
			t.Errorf("event %d: %+v", i, event)
		}
		data, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if _, present := fields["BootComplete"]; present || bytes.Contains(data, []byte("boot_complete")) {
			t.Errorf("internal marker leaked into wire format: %s", data)
		}
	}
}
