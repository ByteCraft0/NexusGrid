package main

import (
	"os"

	"github.com/ByteCraft0/NexusGrid/internal/buildinfo"
)

func main() {
	os.Exit(buildinfo.Run("controller", os.Args[1:], os.Stdout, os.Stderr))
}
