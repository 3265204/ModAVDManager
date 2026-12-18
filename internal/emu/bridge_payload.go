package emu

import (
	"context"
	"modavd/internal/emu/bridgepayload"
	"path/filepath"
	"strings"
	"time"
)

// bridgeGuestHashTimeout bounds the guest's sha256sum of the three installed files (a few MB).
const bridgeGuestHashTimeout = 15 * time.Second

// bridgePayloadDir is the payload of the SDK the instance runs on (the script's default is <root>\sdk, the same in a
// package root).
func (m *Manager) bridgePayloadDir() string {
	return filepath.Join(m.Root.RuntimeSDK(), "emulator", "resources", "modavd")
}

// bridgeGuestHashScript prints, for each of targets, "<sha256> <target>", "- <target>" when it is not there and
// "? <target>" when it is there but cannot be hashed (POSIX sh: the guest's mksh, sh in the tests).
func bridgeGuestHashScript(targets []string) string {
	return "for f in " + strings.Join(targets, " ") + `; do if [ ! -e "$f" ]; then echo "- $f"; ` +
		`elif s=$(sha256sum "$f" 2>/dev/null); then echo "${s%% *} $f"; else echo "? $f"; fi; done`
}

func (m *Manager) guestBridgeID(ctx context.Context, i int, requireAll bool) string {
	if !regularFile(bridgeMarker(m.Root, i)) || m.guestBridge(ctx, i) != bridgeProp {
		return ""
	}
	res := m.shell(ctx, i, bridgeGuestHashScript(bridgepayload.Targets()), bridgeGuestHashTimeout)
	if res.Code != 0 {
		return ""
	}
	return bridgepayload.GuestID(res.Out, requireAll)
}

func isSHA256Hex(s string) bool { return bridgepayload.IsDigest(s) }
