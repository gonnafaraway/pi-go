package execution

import (
	"context"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 4 && os.Getenv("PI_TEST_KEEP") == "yes" {
		var err error
		switch os.Args[1] {
		case "serve":
			err = ServeDaemon(context.Background(), os.Stdin, os.Stdout, os.Args[3])
		case "hold":
			err = HoldTerminal(os.Args[2], os.Args[3], os.Stdin, os.Stdout)
		default:
			os.Exit(m.Run())
		}
		if err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}
