//go:build !linux

package gametranslator

import "context"

// EvdevHotkeyListener is a no-op stub on non-Linux platforms.
type EvdevHotkeyListener struct{}

func NewEvdevHotkeyListener(_ HUDConfig, _ func(action string)) *EvdevHotkeyListener {
	return &EvdevHotkeyListener{}
}

func (*EvdevHotkeyListener) UpdateConfig(_ HUDConfig) {}
func (*EvdevHotkeyListener) Start(_ context.Context)  {}
