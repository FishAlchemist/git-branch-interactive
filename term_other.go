//go:build !windows

package main

func enableVTOutput() (func(), error) {
	return func() {}, nil
}
