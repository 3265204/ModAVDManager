//go:build windows

package main

import "modavd/internal/platform/win/uiwindow"

func runUIWindow(args []string) int { return uiwindow.Run(args) }
