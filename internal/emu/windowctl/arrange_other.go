//go:build !windows

package windowctl

import "context"

func (*Service) ArrangeWindows(context.Context) (int, error) {
	return 0, requireWindows()
}
