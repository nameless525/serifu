package shell

import (
	"fmt"
	"os"
	"testing"
)

// The packages are only built with the corrected library, see packaging/phone/shell.go. SERIFU_SHELL=own says
// that this is such a build. In others nothing here is used, so there is nothing to test.
func TestMain(m *testing.M) {
	if !Sound() {
		fmt.Println("the shell library is as it came")
		if os.Getenv("SERIFU_SHELL") == "own" {
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}
