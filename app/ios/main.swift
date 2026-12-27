// The app for iPhone and iPad: the page in a web view, and the server that serves it, in one process.
// docs/SPEC.md, section 17.
import UIKit

trace("main")
_ = Setup.places
#if targetEnvironment(simulator)
Setup.prepareDemo()
#endif
let core = Core()
core.start() // before anything else, so that it gets ready while the window opens
UIApplicationMain(CommandLine.argc, CommandLine.unsafeArgv, nil, NSStringFromClass(AppDelegate.self))
