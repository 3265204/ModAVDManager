//go:build windows && amd64

package hostsched

import (
	"sync"

	"modavd/internal/host"
)

var hostCCDs = sync.OnceValue(func() []ccd { return topology(host.CCDTopology()) })

func openWorkers(p host.Process, count int, write bool) []worker {
	threads, ok := host.WHPXThreads(p, count, write)
	if !ok {
		return nil
	}
	out := make([]worker, len(threads))
	for i, t := range threads {
		out[i] = t
	}
	return out
}

func cpuTimes() []cpuTime {
	times, ok := host.LogicalProcessorTimes()
	if !ok {
		return nil
	}
	out := make([]cpuTime, len(times))
	for i, t := range times {
		out[i] = cpuTime{total: t.Kernel + t.User, idle: t.Idle}
	}
	return out
}
