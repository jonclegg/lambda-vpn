import AppKit

signal(SIGPIPE, SIG_IGN)
let application = NSApplication.shared
let delegate = Menu()
application.setActivationPolicy(.accessory)
application.delegate = delegate
application.run()
