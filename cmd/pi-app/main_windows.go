// Command pi-app starts the Pi Roam window.
package main

import (
	"os"

	"github.com/gonnafaraway/pi-go/internal/api/transport/desktop"
)

func main() {
	os.Exit(desktop.Run(os.Args[1:]))
}
