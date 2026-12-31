package hostsched

import (
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"time"

	"modavd/internal/host"
	"modavd/internal/instsettings"
)

// CCDGroup describes one shared L3 in increasing order of the first logical
// processor. Its ID is local to this topology, not a firmware die number.
type CCDGroup struct {
	ID       int    `json:"id"`
	CPUs     string `json:"cpus"`
	Cores    int    `json:"cores"`
	Logical  int    `json:"logical"`
	CacheMiB int    `json:"cache_mib"`
}

type ccd struct {
	CCDGroup
	mask     uint64
	siblings []uint64
}

func topology(l3 []host.L3Group, cores []uint64) []ccd {
	if len(l3) < 2 {
		return nil
	}
	slices.SortFunc(l3, func(a, b host.L3Group) int { return bits.TrailingZeros64(a.Mask) - bits.TrailingZeros64(b.Mask) })
	var groups []ccd
	var covered uint64
	for id, g := range l3 {
		if g.Mask == 0 || covered&g.Mask != 0 {
			return nil
		}
		covered |= g.Mask
		node := ccd{CCDGroup: CCDGroup{ID: id, CPUs: strings.ReplaceAll(FormatMask(g.Mask), "–", "-"),
			Logical: bits.OnesCount64(g.Mask), CacheMiB: int(g.Size >> 20)}, mask: g.Mask}
		var found uint64
		for _, pair := range cores {
			if pair&g.Mask == 0 {
				continue
			}
			if pair&g.Mask != pair || pair&found != 0 {
				return nil
			}
			found |= pair
			node.siblings = append(node.siblings, pair)
		}
		if found != g.Mask {
			return nil
		}
		node.Cores = len(node.siblings)
		groups = append(groups, node)
	}
	return groups
}

func CCDOptions() []CCDGroup {
	groups := hostCCDs()
	options := make([]CCDGroup, 0, len(groups))
	for _, g := range groups {
		options = append(options, g.CCDGroup)
	}
	return options
}

// Always allow clearing a saved choice after moving an instance to another host.
func CCDSupported(mode string, groups []CCDGroup) bool {
	if mode == instsettings.AutoValue {
		return true
	}
	if len(groups) < 2 {
		return false
	}
	if mode == "off" || mode == "balanced" {
		return true
	}
	for _, g := range groups {
		if strconv.Itoa(g.ID) == mode {
			return true
		}
	}
	return false
}

func smp(args []string) int {
	count := 0
	for i, arg := range args {
		if arg != "-smp" {
			continue
		}
		if count != 0 || i+1 >= len(args) {
			return 0
		}
		n, err := strconv.Atoi(args[i+1])
		if err != nil || n < 1 || n > 64 || strconv.Itoa(n) != args[i+1] {
			return 0
		}
		count = n
	}
	return count
}

// eligible never widens the common mask or uses SMT to replace an unavailable
// physical core unless the vCPU count exceeds the whole group's physical size.
func eligible(groups []ccd, allowed uint64, count int) []ccd {
	var out []ccd
	for _, g := range groups {
		g.mask &= allowed
		available := 0
		for _, pair := range g.siblings {
			if pair&g.mask != 0 {
				available++
			}
		}
		if count > 0 && bits.OnesCount64(g.mask) >= count && available >= min(count, g.Cores) {
			out = append(out, g)
		}
	}
	return out
}

type worker interface {
	Mask() uint64
	Swap(uint64) uint64
	CPUTime() (uint64, bool)
	Close()
}

type binding struct {
	workers           []worker
	original, applied []uint64
	groups            []ccd
	active            int
}

func newBinding(workers []worker, groups []ccd) *binding {
	if len(workers) == 0 {
		return nil
	}
	b := &binding{workers: workers, active: -1}
	common := ^uint64(0)
	for _, w := range workers {
		mask := w.Mask()
		common &= mask
		b.original = append(b.original, mask)
	}
	b.applied = slices.Clone(b.original)
	b.groups = eligible(groups, common, len(workers))
	if len(b.groups) == 0 {
		return nil
	}
	return b
}

func (b *binding) intact() bool {
	for i, w := range b.workers {
		if w.Mask() != b.applied[i] {
			return false
		}
	}
	return true
}

// Swap returns the actual previous mask. If another tool intervenes between
// the read and the write, put its choice back, never our stale snapshot.
func (b *binding) changeMask(i int, to uint64) bool {
	w, from := b.workers[i], b.applied[i]
	if w.Mask() != from {
		return false
	}
	if from == to {
		return true
	}
	prev := w.Swap(to)
	if prev == 0 {
		return false
	}
	if prev != from {
		if w.Mask() == to {
			w.Swap(prev)
		}
		return false
	}
	// The write succeeded even if verification fails. Keep it in the
	// rollback set until we know that the thread has changed hands.
	b.applied[i] = to
	return w.Mask() == to
}

func (b *binding) restore() bool {
	ok := true
	for i := range b.workers {
		if b.applied[i] == b.original[i] {
			continue
		}
		if !b.changeMask(i, b.original[i]) {
			ok = false
		}
	}
	b.active = -1
	return ok
}

// Caller ends the session and restores the remaining owned masks on failure.
func (b *binding) bind(target int) bool {
	for _, g := range b.groups {
		if g.ID != target {
			continue
		}
		for i := range b.workers {
			if !b.changeMask(i, g.mask) {
				return false
			}
		}
		b.active = target
		return true
	}
	return false
}

type cpuTime struct{ total, idle uint64 }
type sample struct {
	cpu     []cpuTime
	workers uint64
}

// CPU times and thread times both count 100 ns ticks. Exclude this instance's
// vCPUs from the occupied group to avoid moving away from its own load.
func loads(groups []ccd, prev, now sample, active int) map[int]float64 {
	if len(prev.cpu) != len(now.cpu) || now.workers < prev.workers {
		return nil
	}
	out := make(map[int]float64, len(groups))
	for _, g := range groups {
		var total, idle uint64
		for mask := g.mask; mask != 0; mask &= mask - 1 {
			i := bits.TrailingZeros64(mask)
			if i >= len(now.cpu) {
				return nil
			}
			a, z := prev.cpu[i], now.cpu[i]
			if z.total <= a.total || z.idle < a.idle || z.idle-a.idle > z.total-a.total {
				return nil
			}
			total += z.total - a.total
			idle += z.idle - a.idle
		}
		busy := total - idle
		if g.ID == active {
			busy -= min(busy, now.workers-prev.workers)
		}
		out[g.ID] = float64(busy) / float64(total)
	}
	return out
}

type chooser struct {
	since            time.Time
	pending, samples int
}

// Initial ties prefer more cache, then the first logical CPU. Migrate only
// after 3 consecutive samples with a 15-point advantage and 30s residency.
func (c *chooser) choose(groups []ccd, mode string, active int, load map[int]float64, now time.Time) int {
	if mode != "balanced" {
		c.samples = 0
		for _, g := range groups {
			if strconv.Itoa(g.ID) == mode {
				return g.ID
			}
		}
		return -1
	}
	best := -1
	for i, g := range groups {
		if _, ok := load[g.ID]; !ok {
			c.samples = 0
			return active
		}
		if best < 0 || load[g.ID] < load[groups[best].ID] || load[g.ID] == load[groups[best].ID] && g.CacheMiB > groups[best].CacheMiB {
			best = i
		}
	}
	if best < 0 {
		return -1
	}
	id := groups[best].ID
	if active < 0 {
		return id
	}
	if id == active || load[id]+0.15 > load[active] {
		c.samples = 0
		return active
	}
	if c.pending != id {
		c.pending = id
		c.samples = 0
	}
	c.samples++
	if c.samples < 3 || now.Sub(c.since) < 30*time.Second {
		return active
	}
	c.samples = 0
	return id
}
