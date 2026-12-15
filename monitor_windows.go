//go:build windows

package main

import "syscall"

var (
	mUser32       = syscall.NewLazyDLL("user32.dll")
	pPostMessage  = mUser32.NewProc("PostMessageW")
	pMouseEvent   = mUser32.NewProc("mouse_event")
	pSetExecState = syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")
)

// monitorPower turns the displays off (they wake again on mouse/keyboard
// input or monitorPower(true)). Used by the sleep schedule when the user opts in.
func monitorPower(on bool) {
	const hwndBroadcast, wmSyscommand, scMonitorPower = 0xFFFF, 0x0112, 0xF170
	if !on {
		pPostMessage.Call(hwndBroadcast, wmSyscommand, scMonitorPower, 2)
		return
	}
	const esDisplayRequired = 0x00000002
	pSetExecState.Call(esDisplayRequired) // ask Windows to show the display
	pMouseEvent.Call(0x0001, 0, 0, 0, 0)  // a zero-distance mouse move wakes the monitor
	pPostMessage.Call(hwndBroadcast, wmSyscommand, scMonitorPower, ^uintptr(0)) // -1 = on
}
