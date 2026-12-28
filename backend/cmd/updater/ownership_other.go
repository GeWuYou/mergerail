//go:build !unix

package main

func syncOwnership(_, _, _ string) {}
