//go:build !windows

package main

// Non-Windows builds (used for local testing) have no native window.
func runWindow(url string, kiosk bool) bool { return false }

func webviewMissing() {}
