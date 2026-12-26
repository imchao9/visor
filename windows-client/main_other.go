//go:build !windows

package main

import "log"

func main() { log.Fatal("Visor desktop host requires Windows 10/11 x64") }
