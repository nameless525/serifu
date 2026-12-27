package host

import "errors"

// Phone is what an app on a phone or tablet lends Serifu, which runs inside it. Nothing can be started
// there, and what the desktop does elsewhere is the app's to do.
type Phone struct {
	Name             string             // what people call it: "This phone"
	Tools            string             // the folder with ani-cli
	Videos, Pictures string             // where the app may keep them
	Open             func(string) error // shows a web address or a folder
	Reveal           func(string) error // offers what can be done with a file
}

var phone *Phone

// SetPhone has to come before everything else.
func SetPhone(p Phone) { phone = &p }

// OnPhone says that Serifu runs inside an app of a phone.
func OnPhone() bool { return phone != nil }

var errPhone = errors.New("a phone has nothing like that")
