package buildinfo

import (
	"fmt"
	"io"
)

// Version is overridden at release build time via -ldflags "-X github.com/ByteCraft0/NexusGrid/internal/buildinfo.Version=v1.0.0".
var Version = "0.0.0-dev"

func Run(component string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 {
		switch args[0] {
		case "--version":
			fmt.Fprintf(stdout, "NexusGrid %s %s\n", component, Version)
			return 0
		case "--help", "-h":
			fmt.Fprintf(stdout, "NexusGrid %s\nUsage: %s --version\n", component, component)
			return 0
		}
	}

	fmt.Fprintf(stderr, "NexusGrid %s: runtime not implemented yet.\n", component)
	return 2
}
