//go:build !release

package main

const releaseBuild = false

func resolveRootRelease(flagRoot string) string { return "" }
