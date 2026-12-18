package emu

import (
	"testing"

	"modavd/internal/host"
	"modavd/internal/root"
)

func TestIdlepollCap(t *testing.T) {
	cases := []struct{ cores, spare, want int }{
		{6, 10, 6}, // alone in a group of 16: one loop per vCPU
		{6, 6, 6},
		{6, 4, 4},  // second in the group: what is left
		{6, 1, 1},  // one processor left
		{6, 0, 0},  // none left
		{6, -4, 0}, // over-committed
		{4, 26, 4}, // never more loops than vCPUs
	}
	for _, c := range cases {
		if got := idlepollCap(c.cores, c.spare); got != c.want {
			t.Errorf("idlepollCap(%d, %d) = %d, want %d", c.cores, c.spare, got, c.want)
		}
	}
}

// qemuCores without an instance of this root: "-cores N" on the command line, else the default.
func TestQemuCoresCommandLine(t *testing.T) {
	m := &Manager{}
	for _, c := range []struct {
		cmdline []string
		want    int
	}{
		{[]string{"qemu.exe", "-avd", "mas_3", "-cores", "4"}, 4},
		{[]string{"qemu.exe", "-avd", "mas_3"}, 6},
		{[]string{"qemu.exe", "-cores", "x"}, 6},
		{[]string{"qemu.exe", "-cores", "0"}, 6},
		{[]string{"qemu.exe", "-cores"}, 6},
	} {
		if got := m.qemuCores(host.Process{}, c.cmdline, nil, root.PortPlan{}, 6); got != c.want {
			t.Errorf("%v: %d, want %d", c.cmdline, got, c.want)
		}
	}
}
