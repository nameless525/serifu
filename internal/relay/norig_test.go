//go:build !rig

package relay

import "testing"

func let(address string) bool { return CheckAddr("tcp", address, nil) == nil }

func TestThereIsNoRig(t *testing.T) {
	t.Setenv("SERIFU_RIG", "1")
	for _, a := range []string{"127.0.0.1:80", "[::1]:80", "10.0.0.1:80", "169.254.169.254:80"} {
		if let(a) {
			t.Errorf("%s got through", a)
		}
	}
	if !let("1.1.1.1:443") {
		t.Error("a public address was refused")
	}
}
