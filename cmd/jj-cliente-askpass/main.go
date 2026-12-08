package main

import (
	"os"

	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
)

func main() {
	os.Exit(bridge.RunTool("askpass", os.Args[1:]))
}
