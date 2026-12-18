package emu

import "modavd/internal/emu/shutdown"

func shutdownPolicy() shutdown.Policy {
	return shutdown.Policy{HomeWait: homeWait, Resends: shutdownResends, ResendGap: shutdownResendGap, ResendMinLeft: shutdownResendMinLeft}
}
