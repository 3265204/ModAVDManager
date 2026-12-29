package avd

import (
	"runtime"
	"strconv"
	"testing"

	"modavd/internal/engine"
	"modavd/internal/errs"
	"modavd/internal/jsonord"
	"modavd/internal/root"
	"modavd/internal/testutil"
)

// TestListReadsEngine: List fills Instance.Engine from mas-avd.json; no key is
// classic, an unknown value is kept (For then refuses it), a key that is not a
// string is Unknown (never classic), and nothing is written.
func TestListReadsEngine(t *testing.T) {
	r, err := root.New(testutil.TempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Create(r, 3, CreateOptions{MemoryMB: 6144, CPU: 6, DataPartitionGB: AutoDataPartitionGB, FPS: 60}); err != nil {
		t.Fatal(err)
	}
	if err := r.EditInstanceMeta(3, func(meta *jsonord.Obj) error { meta.Delete(root.InstanceEngineKey); return nil }); err != nil {
		t.Fatal(err)
	}
	list, err := List(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Engine != engine.Classic {
		t.Fatalf("List = %+v, want one classic instance", list)
	}

	if err := r.UpdateInstanceMeta(3, map[string]*jsonord.Value{
		root.InstanceEngineKey: jsonord.NewString("next"),
	}); err != nil {
		t.Fatal(err)
	}
	list, err = List(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Engine != engine.Kind("next") {
		t.Fatalf("List after engine=next = %+v, want the raw kind kept", list)
	}

	// A key that is there but not a string is "engine unclear", not classic:
	// the instance stays listed, with a value no entry point may act on.
	for _, bad := range []*jsonord.Value{jsonord.NewInt(1), jsonord.NewObject(), jsonord.NewNull()} {
		if err := r.UpdateInstanceMeta(3, map[string]*jsonord.Value{
			root.InstanceEngineKey: bad,
		}); err != nil {
			t.Fatal(err)
		}
		list, err = List(r)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 1 || list[0].Engine != engine.Unknown {
			t.Fatalf("List after a non-string engine = %+v, want the instance kept as Unknown", list)
		}
	}
}

func TestNextCPUConfig(t *testing.T) {
	limit := 6
	if root.CurrentPlatform().Linux() {
		limit = min(32, max(6, runtime.NumCPU()))
	}
	if _, cpu, _, err := ValidateOptionsFor(engine.Next, nil, nil, nil); err != nil || cpu != 6 {
		t.Fatalf("default %d: %v", cpu, err)
	}
	in := &Instance{Engine: engine.Next, Config: NewIni()}
	for n := 0; n <= 33; n++ {
		_, got, _, err := ValidateOptionsFor(engine.Next, nil, &n, nil)
		raw := strconv.Itoa(n)
		in.Config.Set("hw.cpu.ncore", raw)
		bootErr := in.CheckNextResources(DefaultMemoryMB)
		if n < 1 || n > limit {
			if errs.CodeOf(err) != errs.InvalidArgument || errs.CodeOf(bootErr) != errs.InvalidArgument {
				t.Errorf("%d exceeds range 1-%d: validation %v, boot %v", n, limit, err, bootErr)
			}
		} else if err != nil || bootErr != nil || got != n {
			t.Errorf("%d cores: got %d, validation %v, boot %v", n, got, err, bootErr)
		}
		if in.Config.Value("hw.cpu.ncore") != raw {
			t.Fatalf("boot validation rewrote %d", n)
		}
		_, _, _, classic := ValidateOptionsFor(engine.Classic, nil, &n, nil)
		if (classic == nil) != (n == 2 || n == 4 || n == 6) {
			t.Errorf("Classic %d cores: %v", n, classic)
		}
	}
}

func TestLinuxNextCPURoundTrip(t *testing.T) {
	if !root.CurrentPlatform().Linux() {
		t.Skip("Linux Next")
	}
	r, err := root.New(testutil.TempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	limit := engine.NextMaxCPU()
	in, err := Create(r, 2, CreateOptions{Engine: engine.Next, MemoryMB: 2048, CPU: limit, DataPartitionGB: 16, FPS: 60})
	if err != nil {
		t.Fatal(err)
	}
	if cpu, ok := in.CPU(); !ok || cpu != limit {
		t.Fatalf("created with %d CPUs, want %d", cpu, limit)
	}
	for _, n := range []int{DefaultCPU, limit, limit + 1} {
		_, err := Update(r, 2, UpdateOptions{CPU: &n})
		if n > limit {
			if errs.CodeOf(err) != errs.InvalidArgument {
				t.Fatalf("invalid update to %d: %v", n, err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
		in, err := Get(r, 2)
		if err != nil {
			t.Fatal(err)
		}
		if cpu, ok := in.CPU(); !ok || cpu != min(n, limit) {
			t.Fatalf("after setting %d CPUs, read %d", n, cpu)
		}
	}
}
