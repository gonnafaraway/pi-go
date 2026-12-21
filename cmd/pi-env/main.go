// Command pi-env starts the Pi execution environment.
package main

import (
	"os"

	"github.com/gonnafaraway/pi-go/internal/api/app/daemon"
)

func main() {
	os.Exit(daemon.Run(os.Args[1:]))
}
