//go:build !darwin || !cgo

package core

func SetMacOSURLHandler(func(string)) {}

func registerOSURLHandler() {}
