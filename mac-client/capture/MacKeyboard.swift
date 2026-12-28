import AppKit
import Carbon.HIToolbox
import CoreGraphics
import IOKit.pwr_mgt

private let macKeyMap: [String: CGKeyCode] = [
    "a": 0, "s": 1, "d": 2, "f": 3, "h": 4, "g": 5, "z": 6, "x": 7, "c": 8, "v": 9,
    "b": 11, "q": 12, "w": 13, "e": 14, "r": 15, "y": 16, "t": 17,
    "1": 18, "2": 19, "3": 20, "4": 21, "6": 22, "5": 23, "=": 24, "9": 25, "7": 26,
    "-": 27, "8": 28, "0": 29, "]": 30, "o": 31, "u": 32, "[": 33, "i": 34, "p": 35,
    "enter": 36, "return": 36, "l": 37, "j": 38, "'": 39, "k": 40, ";": 41, "\\": 42,
    ",": 43, "/": 44, "n": 45, "m": 46, ".": 47, "tab": 48, "space": 49, "`": 50, "grave": 50, "backtick": 50,
    "backspace": 51, "delete": 51, "esc": 53, "escape": 53,
    "caps": 57, "capslock": 57, "del": 117, "forwarddelete": 117,
    "home": 115, "pageup": 116, "end": 119, "pagedown": 121,
    "left": 123, "right": 124, "down": 125, "up": 126,
    "f1": 122, "f2": 120, "f3": 99, "f4": 118, "f5": 96, "f6": 97,
    "f7": 98, "f8": 100, "f9": 101, "f10": 109, "f11": 103, "f12": 111
]

struct ConsoleState {
    let awake: Bool
    let ready: Bool
    let locked: Bool

    static func current() -> Self {
        let session = CGSessionCopyCurrentDictionary() as? [String: Any]
        // WindowServer omits the lock bit in an ordinary unlocked Aqua session.
        let locked = session?["CGSSessionScreenIsLocked"] as? Bool == true ||
            NSWorkspace.shared.frontmostApplication?.bundleIdentifier == "com.apple.loginwindow"
        let console = session?[kCGSessionOnConsoleKey as String] as? Bool == true
        let loggedIn = session?[kCGSessionLoginDoneKey as String] as? Bool == true
        return Self(awake: CGDisplayIsAsleep(CGMainDisplayID()) == 0,
                    ready: loggedIn && (console || locked), locked: locked)
    }
}

// Called only by the ordered input worker. Keep the first real key behind display wake.
struct KeyboardWake {
    private var assertion = IOPMAssertionID(0)
    private(set) var locked = false
    private var lastFocus = -Double.infinity

    mutating func prepare(explicit: Bool, read: () -> ConsoleState = ConsoleState.current,
                          now: () -> Double = { ProcessInfo.processInfo.systemUptime },
                          declare: (inout IOPMAssertionID) -> Bool = { id in
                              IOPMAssertionDeclareUserActivity("Visor remote input" as CFString,
                                  kIOPMUserActiveRemote, &id) == kIOReturnSuccess
                          },
                          wait: (useconds_t) -> Void = { usleep($0) },
                          focus: () -> String? = MacKeyboard.focus) -> String? {
        let initial = read()
        let first = initial.locked && (!locked || now() - lastFocus > 12)
        if !explicit && initial.ready && initial.awake && !first {
            locked = initial.locked
            if locked { lastFocus = now() }
            return nil
        }
        guard declare(&assertion) else { return "Display wake failed" }
        // The display can become active before WindowServer switches to loginwindow.
        wait(initial.awake ? 80_000 : 300_000)
        var sawLock = initial.locked
        for _ in 0..<40 {
            let current = read()
            if current.awake && current.ready {
                if sawLock && !current.locked { return "Session changed during wake" }
                if current.locked || !initial.awake {
                    // Control does not type text or toggle the common Shift IME shortcut.
                    if let problem = focus() { return problem }
                    wait(200_000)
                }
                let settled = read()
                // A sleeping desktop may only report the lock after activation.
                if !current.locked && settled.locked {
                    sawLock = true
                    continue
                }
                guard settled.awake, settled.ready, settled.locked == current.locked else {
                    return "Console changed during wake; check screen"
                }
                locked = settled.locked
                lastFocus = now()
                return nil
            }
            wait(50_000)
        }
        return "Display or login session unavailable"
    }
}

struct KeyStroke {
    let code: CGKeyCode
    let flags: CGEventFlags

    var isMissionControlShortcut: Bool {
        code == 126 && flags.subtracting([.maskSecondaryFn, .maskNumericPad]) == .maskControl
    }
}

enum MacKeyboard {
    private static let shifted = Dictionary(uniqueKeysWithValues:
        zip("~!@#$%^&*()_+{}|:\"<>?", "`1234567890-=[]\\;',./"))

    static func printable(_ c: Character) -> KeyStroke? {
        guard let byte = c.asciiValue, (32...126).contains(byte) else { return nil }
        let base = shifted[c] ?? c
        let name = base == " " ? "space" : base.lowercased()
        guard let code = macKeyMap[name] else { return nil }
        return KeyStroke(code: code, flags: c.isUppercase || base != c ? .maskShift : [])
    }

    static func chord(_ keys: [String]) -> KeyStroke? {
        var flags: CGEventFlags = []
        var primary: CGKeyCode?
        for raw in keys {
            let key = raw == " " ? "space" : raw.trimmingCharacters(in: .whitespacesAndNewlines)
            switch key.lowercased() {
            case "cmd", "command", "meta": flags.insert(.maskCommand)
            case "ctrl", "control": flags.insert(.maskControl)
            case "alt", "opt", "option": flags.insert(.maskAlternate)
            case "shift": flags.insert(.maskShift)
            case "fn": flags.insert(.maskSecondaryFn)
            default:
                guard primary == nil else { return nil }
                if key.count == 1, let c = key.first, let stroke = printable(c) {
                    primary = stroke.code
                    flags.formUnion(stroke.flags)
                } else {
                    guard let code = macKeyMap[key.lowercased()] else { return nil }
                    primary = code
                }
            }
        }
        guard let code = primary else { return nil }
        switch code {
        case 123...126: flags.formUnion([.maskSecondaryFn, .maskNumericPad])
        case 115,116,117,119,121, 122,120,99,118,96,97,98,100,101,109,103,111:
            flags.insert(.maskSecondaryFn) // Navigation, forward delete and F1...F12
        default: break
        }
        return KeyStroke(code: code, flags: flags)
    }

    private static let modifiers: [(CGKeyCode, CGEventFlags)] = [
        (59, .maskControl), (58, .maskAlternate),
        (56, .maskShift), (55, .maskCommand)
    ]

    // Prepare the whole chord before posting, including reverse releases. Never leave
    // modifiers held when event allocation fails. Use one isolated source per sequence.
    static func events(_ stroke: KeyStroke, source: CGEventSource, modifierOnly: Bool = false) -> [CGEvent]? {
        var result: [CGEvent] = []
        var flags: CGEventFlags = []
        func append(_ code: CGKeyCode, down: Bool, modifier: Bool) -> Bool {
            guard let event = CGEvent(keyboardEventSource: source, virtualKey: code, keyDown: down) else { return false }
            if modifier { event.type = .flagsChanged }
            event.flags = flags
            result.append(event)
            return true
        }
        for (code, mask) in modifiers where stroke.flags.contains(mask) {
            flags.insert(mask)
            guard append(code, down: true, modifier: true) else { return nil }
        }
        if !modifierOnly {
            // Fn qualifies the primary key. A standalone Fn event triggers Globe shortcuts.
            let held = flags
            flags = stroke.flags
            guard append(stroke.code, down: true, modifier: false),
                  append(stroke.code, down: false, modifier: false) else { return nil }
            flags = held
        }
        for (code, mask) in modifiers.reversed() where stroke.flags.contains(mask) {
            flags.remove(mask)
            guard append(code, down: false, modifier: true) else { return nil }
        }
        return result
    }

    static let activation = KeyStroke(code: 59, flags: .maskControl)

    static func focus() -> String? {
        guard AXIsProcessTrusted() else { return "NEED_ACCESSIBILITY: 请开启 Visor 辅助功能权限" }
        return post(activation, modifierOnly: true)
    }

    static func post(_ stroke: KeyStroke, modifierOnly: Bool = false, typing: Bool = false) -> String? {
        guard let source = CGEventSource(stateID: .privateState),
              let sequence = events(stroke, source: source, modifierOnly: modifierOnly)
        else { return "Cannot create keyboard events" }
        source.localEventsSuppressionInterval = 0
        for event in sequence {
            event.post(tap: .cghidEventTap)
            usleep(event.type == .keyDown && !typing ? 12_000 : 2_000)
        }
        return nil
    }

    static func type(_ text: String, read: () -> ConsoleState = ConsoleState.current,
                     secure: () -> Bool = { IsSecureEventInputEnabled() },
                     send: (KeyStroke) -> String? = { post($0, typing: true) },
                     paste: (String) -> String? = pasteIME) -> String? {
        let console = read()
        guard console.ready, console.awake else { return "Console not ready" }
        // Paste even ASCII IME commits on the desktop to avoid composing them in a Mac IME.
        if !console.locked && !secure() { return paste(text) }
        guard text.utf8.allSatisfy({ (32...126).contains($0) }) else {
            return "Secure input requires the US Mac keyboard"
        }
        for c in text {
            let current = read()
            guard current.ready, current.awake, current.locked == console.locked,
                  current.locked || secure(), let stroke = printable(c)
            else { return "Keyboard input interrupted" }
            if let problem = send(stroke) { return problem }
        }
        return nil
    }

    private static func pasteIME(_ text: String) -> String? {
        let board = NSPasteboard.general
        board.clearContents()
        guard board.setString(text, forType: .string) else { return "Cannot paste IME text" }
        return post(KeyStroke(code: 9, flags: .maskCommand))
    }
}
