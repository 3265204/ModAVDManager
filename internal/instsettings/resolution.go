package instsettings

import (
	"fmt"
	"strconv"
	"strings"
)

// The sizes the emulator's display takes.
const (
	MinDisplayEdge = 160
	MaxDisplayEdge = 4096
)

// ValidResolution: the unrotated canvas, both edges even and in range. Portrait is a setting of its own.
func ValidResolution(width, height int) bool {
	return width >= height && height >= MinDisplayEdge && width <= MaxDisplayEdge && width%2 == 0 && height%2 == 0
}

// ParseResolution reads "1600x900" (any case, spaces around); ok is false for anything else, auto and a size
// ValidResolution refuses included.
func ParseResolution(text string) (width, height int, ok bool) {
	w, h, _ := strings.Cut(strings.ToLower(strings.TrimSpace(text)), "x")
	width, errW := strconv.Atoi(w)
	height, errH := strconv.Atoi(h)
	if errW != nil || errH != nil || !ValidResolution(width, height) {
		return 0, 0, false
	}
	return width, height, true
}

// FormatResolution is a size as the file holds it.
func FormatResolution(width, height int) string { return fmt.Sprintf("%dx%d", width, height) }
