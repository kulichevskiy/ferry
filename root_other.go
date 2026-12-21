//go:build !darwin

package main

import "os"

func volumeIdentity(*os.Root) string { return "" }
