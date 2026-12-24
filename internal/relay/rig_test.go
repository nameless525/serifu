//go:build rig

package relay

import "testing"

func let(address string) bool { return CheckAddr("tcp", address, nil) == nil }

func TestTheRigLetsOnlyLoopbackIn(t *testing.T) {
	t.Setenv("SERIFU_RIG", "")
	if let("127.0.0.1:80") || !let("1.1.1.1:443") {
		t.Error("without the variable a rigged build is like any other")
	}
	t.Setenv("SERIFU_RIG", "1")
	for _, a := range []string{"127.0.0.1:80", "127.9.9.9:80", "[::1]:80", "[::ffff:127.0.0.1]:80", "1.1.1.1:443"} {
		if !let(a) {
			t.Errorf("%s was refused", a)
		}
	}
	for _, a := range []string{"10.0.0.1:80", "192.168.1.1:80", "172.16.0.1:80", "169.254.169.254:80", "0.0.0.0:80", "[::]:80", "[fe80::1]:80", "[fd00::1]:80", "100.64.0.1:80", "224.0.0.1:80"} {
		if let(a) {
			t.Errorf("%s got through", a)
		}
	}
}
