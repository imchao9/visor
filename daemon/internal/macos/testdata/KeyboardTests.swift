import CoreGraphics
import Foundation

@main
struct KeyboardTests {
    static func main() {
        switch CommandLine.arguments[1] {
        case "ASCII": ascii()
        case "Modifiers": modifiers()
        case "Wake": wake()
        case "SecureText": secureText()
        default: fatalError()
        }
    }

    static func ascii() {
        let rows: [(String, String, [CGKeyCode])] = [
            ("`1234567890-=", "~!@#$%^&*()_+", [50,18,19,20,21,23,22,26,28,25,29,27,24]),
            ("qwertyuiop[]\\", "QWERTYUIOP{}|", [12,13,14,15,17,16,32,34,31,35,33,30,42]),
            ("asdfghjkl;'", "ASDFGHJKL:\"", [0,1,2,3,5,4,38,40,37,41,39]),
            ("zxcvbnm,./", "ZXCVBNM<>?", [6,7,8,9,11,45,46,43,47,44]),
            (" ", "", [49])
        ]
        let source = CGEventSource(stateID: .privateState)!
        var seen = Set<UInt8>()
        for (base, shifted, codes) in rows {
            for (chars, flags) in [(base, CGEventFlags()), (shifted, CGEventFlags.maskShift)] {
                for (c, code) in zip(chars, codes) {
                    let stroke = MacKeyboard.printable(c)!
                    precondition(stroke.code == code && stroke.flags == flags)
                    let events = MacKeyboard.events(stroke, source: source)!
                    let keys = events.filter { $0.type != .flagsChanged }
                    precondition(keys.map(\.type) == [.keyDown, .keyUp])
                    precondition(keys.allSatisfy { $0.flags == flags && $0.getIntegerValueField(.keyboardEventKeycode) == code })
                    seen.insert(c.asciiValue!)
                }
            }
        }
        precondition(seen == Set(UInt8(32)...126))
        for c: Character in ["\n", "\t", "中", "🙂"] { precondition(MacKeyboard.printable(c) == nil) }
    }

    static func modifiers() {
        let source = CGEventSource(stateID: .privateState)!
        let stroke = MacKeyboard.chord(["fn", "cmd", "alt", "ctrl", "shift", "q"])!
        let events = MacKeyboard.events(stroke, source: source)!
        precondition(events.map { $0.getIntegerValueField(.keyboardEventKeycode) } == [59,58,56,55,12,12,55,56,58,59])
        let masks: [CGEventFlags] = [.maskControl,.maskAlternate,.maskShift,.maskCommand]
        var flags: CGEventFlags = []
        for (i, mask) in masks.enumerated() {
            precondition(events[9-i].flags == flags)
            flags.insert(mask)
            precondition(events[i].type == .flagsChanged && events[i].flags == flags)
        }
        flags.insert(.maskSecondaryFn)
        precondition(events[4].flags == flags && events[5].flags == flags)
        precondition(MacKeyboard.chord(["shift","="])!.code == MacKeyboard.chord(["+"])!.code)
        precondition(MacKeyboard.chord(["a","b"]) == nil && MacKeyboard.chord(["fn"]) == nil)
        precondition(MacKeyboard.chord(["ctrl","up"])!.isMissionControlShortcut &&
                     !MacKeyboard.chord(["ctrl","shift","up"])!.isMissionControlShortcut)
        for (key, code) in zip(["return","tab","backspace","del","esc","left","right","up","down"] + (1...12).map { "f\($0)" },
                               [36,48,51,117,53,123,124,126,125,122,120,99,118,96,97,98,100,101,109,103,111]) {
            precondition(MacKeyboard.chord([key])!.code == code)
        }
        for key in ["home","pageup","end","pagedown","forwarddelete","del","left","right","up","down"] + (1...12).map({ "f\($0)" }) {
            let expected: CGEventFlags = ["left","right","up","down"].contains(key) ? [.maskSecondaryFn,.maskNumericPad] : .maskSecondaryFn
            let sequence = MacKeyboard.events(MacKeyboard.chord([key])!, source: source)!
            precondition(sequence.count == 2 && sequence.allSatisfy { $0.flags == expected })
        }
        let focus = MacKeyboard.events(MacKeyboard.activation, source: source, modifierOnly: true)!
        precondition(focus.allSatisfy { $0.getIntegerValueField(.keyboardEventKeycode) == 59 })
        precondition(focus.map(\.type) == [.flagsChanged,.flagsChanged] && focus.last!.flags == [])
    }

    static func secureText() {
        let desktop = ConsoleState(awake: true, ready: true, locked: false)
        let login = ConsoleState(awake: true, ready: true, locked: true)
        var strokes = [KeyStroke]()
        var pasted = false
        func run(_ text: String, state: ConsoleState, secure: Bool) -> String? {
            MacKeyboard.type(text, read: { state }, secure: { secure },
                             send: { strokes.append($0); return nil },
                             paste: { _ in pasted = true; return nil })
        }
        let chars = String((32...126).map { Character(UnicodeScalar($0)!) })
        precondition(run(chars, state: login, secure: true) == nil && strokes.count == 95 && !pasted)
        precondition(run("x中", state: login, secure: false) != nil)
        precondition(run("y\n", state: desktop, secure: true) != nil)
        precondition(!pasted && strokes.count == 95)
        precondition(run("a!", state: desktop, secure: true) == nil && strokes.count == 97 && !pasted)
        precondition(run("git status", state: desktop, secure: false) == nil && pasted && strokes.count == 97)
        pasted = false
        precondition(run("中\n", state: desktop, secure: false) == nil && pasted)
        var state = login
        let error = MacKeyboard.type("ab", read: { state },
            send: { _ in state = desktop; return nil }, paste: { _ in fatalError() })
        precondition(error != nil)
        var protected = true
        let lostFocus = MacKeyboard.type("ab", read: { desktop }, secure: { protected },
            send: { _ in protected = false; return nil }, paste: { _ in fatalError() })
        precondition(lostFocus != nil)
    }

    static func wake() {
        let desktop = ConsoleState(awake: true, ready: true, locked: false)
        let sleeping = ConsoleState(awake: false, ready: false, locked: true)
        let login = ConsoleState(awake: true, ready: true, locked: true)
        var gate = KeyboardWake()
        var steps: [String] = []
        func prepare(_ states: [ConsoleState], explicit: Bool = false, power: Bool = true, access: Bool = true) -> String? {
            var i = 0
            return gate.prepare(explicit: explicit, read: {
                defer { i += 1 }
                return states[min(i,states.count-1)]
            }, now: { 10 }, declare: { _ in steps.append("power"); return power },
            wait: { _ in steps.append("wait") }, focus: { steps.append("control"); return access ? nil : "denied" })
        }
        precondition(prepare([desktop]) == nil && steps.isEmpty)
        precondition(prepare([desktop], explicit: true) == nil && steps == ["power","wait"])
        steps = []
        precondition(prepare([sleeping,sleeping,login]) == nil && steps == ["power","wait","wait","control","wait"])
        steps = []
        precondition(prepare([login]) == nil && steps.isEmpty)
        precondition(prepare([login], explicit: true) == nil && steps == ["power","wait","control","wait"])
        steps = []
        precondition(prepare([desktop]) == nil && prepare([login]) == nil && steps.contains("control"))
        steps = []
        precondition(prepare([sleeping]) != nil && !steps.contains("control"))
        precondition(prepare([sleeping,desktop]) != nil)
        let dark = ConsoleState(awake: false, ready: true, locked: false)
        precondition(prepare([dark,desktop,login]) == nil && gate.locked)
        precondition(prepare([login], explicit: true, power: false) != nil)
        precondition(prepare([login], explicit: true, access: false) == "denied")
    }
}
