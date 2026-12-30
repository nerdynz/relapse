import AppKit
import CoreServices
import Foundation

// The browsers Relapse can ask, and the AppleScript that reads the active tab
// of the front window: {address, title, window mode}. Only this script is
// ever sent, read-only, and only to a browser the user turned on.

private struct Known {
    let bundleID: String
    let script: (String) -> String
}

/// Chromium's browsers share Chrome's terms; `mode` is "incognito" for a
/// private window, where the browser has it.
private func chromium(_ id: String) -> String {
    """
    with timeout of 2 seconds
    \ttell application id "\(id)"
    \t\tif (count of windows) is 0 then return {"", "", ""}
    \t\tset w to front window
    \t\tset m to ""
    \t\ttry
    \t\t\tset m to mode of w
    \t\tend try
    \t\tif m is "incognito" then return {"", "", m}
    \t\treturn {URL of active tab of w, title of active tab of w, m}
    \tend tell
    end timeout
    """
}

/// Chromium's script in Chrome's raw codes, for a browser that ships
/// Chrome's dictionary without telling macOS where it is (no
/// OSAScriptingDefinition in its Info.plist), as Crest: its terms do not
/// compile by name. Crest does not answer `count of windows`: no window is
/// the error of asking for the front one.
private func chromiumCodes(_ id: String) -> String {
    """
    with timeout of 2 seconds
    \ttell application id "\(id)"
    \t\ttry
    \t\t\tset w to front window
    \t\ton error
    \t\t\treturn {"", "", ""}
    \t\tend try
    \t\tset m to ""
    \t\ttry
    \t\t\tset m to «class mode» of w
    \t\tend try
    \t\tif m is "incognito" then return {"", "", m}
    \t\treturn {«class URL » of «class acTa» of w, «class pnam» of «class acTa» of w, m}
    \tend tell
    end timeout
    """
}

/// Safari does not tell its private windows apart.
private func safari(_ id: String) -> String {
    """
    with timeout of 2 seconds
    \ttell application id "\(id)"
    \t\tif (count of windows) is 0 then return {"", "", ""}
    \t\tset t to current tab of front window
    \t\treturn {URL of t, name of t, ""}
    \tend tell
    end timeout
    """
}

private let known: [Known] = [
    Known(bundleID: "com.apple.Safari", script: safari),
    Known(bundleID: "com.apple.SafariTechnologyPreview", script: safari),
    Known(bundleID: "com.google.Chrome", script: chromium),
    Known(bundleID: "com.google.Chrome.beta", script: chromium),
    Known(bundleID: "com.google.Chrome.canary", script: chromium),
    Known(bundleID: "com.google.Chrome.dev", script: chromium),
    Known(bundleID: "org.chromium.Chromium", script: chromium),
    Known(bundleID: "com.brave.Browser", script: chromium),
    Known(bundleID: "com.brave.Browser.beta", script: chromium),
    Known(bundleID: "com.brave.Browser.nightly", script: chromium),
    Known(bundleID: "com.microsoft.edgemac", script: chromium),
    Known(bundleID: "com.microsoft.edgemac.Beta", script: chromium),
    Known(bundleID: "com.microsoft.edgemac.Dev", script: chromium),
    Known(bundleID: "com.microsoft.edgemac.Canary", script: chromium),
    Known(bundleID: "com.vivaldi.Vivaldi", script: chromium),
    Known(bundleID: "com.vivaldi.Vivaldi.snapshot", script: chromium),
    Known(bundleID: "com.operasoftware.Opera", script: chromium),
    Known(bundleID: "com.operasoftware.OperaGX", script: chromium),
    Known(bundleID: "com.operasoftware.OperaDeveloper", script: chromium),
    Known(bundleID: "company.thebrowser.Browser", script: chromium),
    Known(bundleID: "com.pauldavis.crest", script: chromiumCodes),
]

func makeBrowsers() throws -> any Browsers { AppleScriptBrowsers() }

final class AppleScriptBrowsers: Browsers, @unchecked Sendable {
    /// Scripts compiled once per browser; touched on the main thread only.
    private var compiled: [String: NSAppleScript] = [:]

    func installed() -> [Browser] {
        known.compactMap { k in
            guard let url = NSWorkspace.shared.urlForApplication(withBundleIdentifier: k.bundleID) else { return nil }
            let name = FileManager.default.displayName(atPath: url.path)
            return Browser(bundleID: k.bundleID, name: name.hasSuffix(".app") ? String(name.dropLast(4)) : name)
        }
    }

    func permission(bundleID: String, ask: Bool) -> Permission {
        let target = NSAppleEventDescriptor(bundleIdentifier: bundleID)
        guard let desc = target.aeDesc else { return .unknown }
        let status = AEDeterminePermissionToAutomateTarget(desc, typeWildCard, typeWildCard, ask)
        switch Int(status) {
        case Int(noErr): return .granted
        case Int(errAEEventNotPermitted): return .denied
        case Int(errAEEventWouldRequireUserConsent): return .notAsked
        case Int(procNotFound): return .notRunning
        default: return .unknown
        }
    }

    @MainActor
    func front(allowed: [String]) throws -> Page {
        guard let app = NSWorkspace.shared.frontmostApplication, let id = app.bundleIdentifier,
              allowed.contains(id), let k = known.first(where: { $0.bundleID == id }) else {
            throw ApplescriptError.notAllowed
        }
        // Never let a capture be what makes macOS ask the user: only the
        // button in Settings asks.
        guard permission(bundleID: id, ask: false) == .granted else { throw ApplescriptError.notAllowed }

        let script: NSAppleScript
        if let s = compiled[id] {
            script = s
        } else {
            guard let s = NSAppleScript(source: k.script(id)) else { throw NativeError.unsupported }
            var error: NSDictionary?
            guard s.compileAndReturnError(&error) else {
                throw NSError(domain: "AppleScript", code: 1, userInfo: [NSLocalizedDescriptionKey: "compile: \(error ?? [:])"])
            }
            compiled[id] = s
            script = s
        }
        var error: NSDictionary?
        let result = script.executeAndReturnError(&error)
        if let error {
            throw NSError(domain: "AppleScript", code: 2, userInfo: [NSLocalizedDescriptionKey: "\(error)"])
        }
        let item = { (i: Int) in result.numberOfItems >= i ? result.atIndex(i)?.stringValue ?? "" : "" }
        if item(3) == "incognito" { throw ApplescriptError.private }
        return Page(bundleID: id, app: app.localizedName ?? "", title: item(2), url: tidy(item(1)))
    }
}

/// A file as its path; a web page without its query and fragment, which may
/// hold tokens and searches, or a user and password.
func tidy(_ location: String) -> String {
    guard let url = URL(string: location), let scheme = url.scheme else { return location }
    if scheme == "file" { return url.path }
    guard var parts = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return "" }
    parts.query = nil
    parts.fragment = nil
    parts.user = nil
    parts.password = nil
    return parts.string ?? ""
}
