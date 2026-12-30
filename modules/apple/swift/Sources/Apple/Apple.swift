import AppKit
import ApplicationServices
import Foundation
import IOKit.pwr_mgt
import ServiceManagement
#if canImport(FoundationModels)
import FoundationModels
#endif

// MARK: Focus

func makeFocus() throws -> any Focus { AXFocus() }

final class AXFocus: Focus {
    func trusted(ask: Bool) -> Bool {
        let options = ["AXTrustedCheckOptionPrompt": ask] as CFDictionary
        return AXIsProcessTrustedWithOptions(options)
    }

    func front() throws -> Front {
        guard let app = NSWorkspace.shared.frontmostApplication else { return Front(app: "", title: "", location: "") }
        let name = app.localizedName ?? ""
        guard AXIsProcessTrusted() else { return Front(app: name, title: "", location: "") }
        let ax = AXUIElementCreateApplication(app.processIdentifier)
        // Don't let a hung app stall the capture.
        AXUIElementSetMessagingTimeout(ax, 0.25)
        guard let window: AXUIElement = attribute(ax, "AXFocusedWindow") else {
            return Front(app: name, title: "", location: "")
        }
        let title: String = attribute(window, "AXTitle") ?? ""
        var location = ""
        if let doc: String = attribute(window, "AXDocument") {
            location = doc
        } else if let url = webAreaURL(in: window) {
            location = url
        }
        return Front(app: name, title: title, location: tidy(location))
    }

    func windows(app: String) throws -> [AppWindow] {
        guard AXIsProcessTrusted() else { return [] }
        var out: [AppWindow] = []
        for running in NSWorkspace.shared.runningApplications where running.localizedName == app {
            let ax = AXUIElementCreateApplication(running.processIdentifier)
            AXUIElementSetMessagingTimeout(ax, 0.25)
            guard let windows: [AXUIElement] = attribute(ax, "AXWindows") else { continue }
            for window in windows {
                var position = CGPoint.zero
                var size = CGSize.zero
                if let v = axValue(window, "AXPosition") { AXValueGetValue(v, .cgPoint, &position) }
                if let v = axValue(window, "AXSize") { AXValueGetValue(v, .cgSize, &size) }
                let location = (attribute(window, "AXDocument") as String?) ?? webAreaURL(in: window) ?? ""
                out.append(AppWindow(title: attribute(window, "AXTitle") ?? "", location: tidy(location),
                                     x: Int(position.x), y: Int(position.y),
                                     width: Int(size.width), height: Int(size.height)))
            }
        }
        return out
    }

    /// Reads an AXValue attribute (position, size).
    private func axValue(_ e: AXUIElement, _ name: String) -> AXValue? {
        var value: AnyObject?
        guard AXUIElementCopyAttributeValue(e, name as CFString, &value) == .success, let v = value,
              CFGetTypeID(v) == AXValueGetTypeID() else { return nil }
        return (v as! AXValue)
    }

    /// URL of the page in a browser window, from its web area a few levels down.
    /// Depth limited because apps like Finder have hundreds of elements.
    private func webAreaURL(in window: AXUIElement) -> String? {
        var queue: [(AXUIElement, Int)] = [(window, 0)]
        var seen = 0
        while !queue.isEmpty && seen < 200 {
            let (e, depth) = queue.removeFirst()
            seen += 1
            if (attribute(e, "AXRole") as String?) == "AXWebArea" {
                if let url: URL = attribute(e, "AXURL") { return url.absoluteString }
                if let url: String = attribute(e, "AXURL") { return url }
            }
            if depth < 8, let kids: [AXUIElement] = attribute(e, "AXChildren") {
                queue += kids.map { ($0, depth + 1) }
            }
        }
        return nil
    }

    private func attribute<T>(_ e: AXUIElement, _ name: String) -> T? {
        var value: AnyObject?
        guard AXUIElementCopyAttributeValue(e, name as CFString, &value) == .success else { return nil }
        if T.self == AXUIElement.self, let v = value, CFGetTypeID(v) == AXUIElementGetTypeID() {
            return (v as! AXUIElement) as? T
        }
        return value as? T
    }

    /// File path, or URL without query and fragment.
    private func tidy(_ location: String) -> String {
        guard let url = URL(string: location), let scheme = url.scheme else { return location }
        if scheme == "file" { return url.path }
        guard var parts = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return "" }
        parts.query = nil
        parts.fragment = nil
        parts.user = nil
        parts.password = nil
        return parts.string ?? ""
    }
}

// MARK: Presence

func makePresence() throws -> any Presence { SystemPresence() }

final class SystemPresence: Presence {
    func idleSeconds() -> Double {
        // kCGAnyInputEventType
        CGEventSource.secondsSinceLastEventType(.hidSystemState, eventType: CGEventType(rawValue: ~0)!)
    }

    func displayKeptAwake() -> Bool {
        var status: Unmanaged<CFDictionary>?
        guard IOPMCopyAssertionsStatus(&status) == kIOReturnSuccess,
              let dict = status?.takeRetainedValue() as? [String: Any] else { return false }
        for key in [kIOPMAssertPreventUserIdleDisplaySleep as String, "NoDisplaySleepAssertion"] {
            if let n = dict[key] as? Int, n > 0 { return true }
        }
        return false
    }

    func locked() -> Bool {
        guard let session = CGSessionCopyCurrentDictionary() as? [String: Any] else { return false }
        if session["CGSSessionScreenIsLocked"] as? Bool == true { return true }
        return session[kCGSessionOnConsoleKey as String] as? Bool == false
    }
}

// MARK: LoginItem

func makeLoginItem() throws -> any LoginItem { MainAppLoginItem() }

final class MainAppLoginItem: LoginItem {
    func status() -> LoginStatus {
        switch SMAppService.mainApp.status {
        case .enabled: return .loginOn
        case .requiresApproval: return .loginNeedsApproval
        default: return .loginOff
        }
    }

    func setEnabled(on: Bool) throws {
        let app = SMAppService.mainApp
        if on {
            // Registering again when already registered or pending fails.
            if app.status == .notRegistered || app.status == .notFound { try app.register() }
        } else if app.status != .notRegistered {
            try app.unregister()
        }
    }

    func openSettings() {
        SMAppService.openSystemSettingsLoginItems()
    }
}

// MARK: Model

func makeModel() throws -> any Model {
    #if canImport(FoundationModels)
    if #available(macOS 26, *) { return SummaryModel() }
    #endif
    throw NativeError.unsupported
}

#if canImport(FoundationModels)
@available(macOS 26, *)
@Generable
struct GeneratedSummary {
    @Guide(description: "A short, plain summary of what the person is doing, from the window title and web address. At most 12 words.")
    var description: String
    @Guide(description: "The kind of work.", .anyOf(Activity.allCases.map(\.rawValue)))
    var activity: String
    @Guide(description: "The project, repository or document the title or address names. Otherwise empty.")
    var project: String
    @Guide(description: "The client company the title or address names. Otherwise empty.")
    var client: String
}

@available(macOS 26, *)
final class SummaryModel: Model {
    private let model = SystemLanguageModel(guardrails: .permissiveContentTransformations)

    static let instructions = """
    Summarise what someone is doing on their computer, in one short line, from the app, \
    the window title and the web address or file. Use only what is given.
    """

    static let seenInstructions = """
    Summarise what someone is doing on their computer, in one short line, from the app, \
    the window title, the web address or file, and a screenshot of their screen. \
    Use only what is given.
    """

    func ready() throws {
        switch model.availability {
        case .available: return
        case .unavailable(.appleIntelligenceNotEnabled): throw AppleError.notEnabled
        case .unavailable(.modelNotReady): throw AppleError.notReady
        default: throw NativeError.unsupported
        }
    }

    func summarize(in shown: Shown) async throws -> Summary {
        // Include the screenshot on macOS 27+.
        var e: (description: String, activity: String, project: String, client: String)
        var hint = ""
        if #available(macOS 27, *), let image = imageURL(shown) {
            let g: GeneratedSeenSummary = try await generate(instructions: Self.seenInstructions) {
                prompt(shown)
                Attachment(imageURL: image)
            }
            e = (g.description, g.activity, g.project, g.client)
            hint = g.hint.trimmingCharacters(in: .whitespacesAndNewlines)
        } else {
            let g: GeneratedSummary = try await generate(instructions: Self.instructions) { prompt(shown) }
            e = (g.description, g.activity, g.project, g.client)
        }
        // Only keep names that actually appear in the title or URL.
        let given = shown.title + "\n" + shown.location
        func named(_ s: String) -> String {
            let s = s.trimmingCharacters(in: .whitespacesAndNewlines)
            return s.count <= 60 && given.range(of: s, options: .caseInsensitive) != nil ? s : ""
        }
        let ref = reference(shown)
        var project = repository(shown.location) ?? named(e.project)
        if project == ref { project = "" }
        var description = e.description.trimmingCharacters(in: .whitespacesAndNewlines)
        if description.isEmpty {
            description = shown.title.isEmpty ? shown.location : shown.title
        }
        return Summary(client: named(e.client), project: project, reference: ref,
                       activity: Activity(rawValue: e.activity) ?? .other, description: description, hint: hint)
    }

    /// Image URL if there is one and the model supports images.
    @available(macOS 27, *)
    private func imageURL(_ s: Shown) -> URL? {
        guard !s.image.isEmpty, model.capabilities.contains(.vision),
              FileManager.default.fileExists(atPath: s.image) else { return nil }
        return URL(fileURLWithPath: s.image)
    }

    static let periodInstructions = """
    Summarise what someone worked on over a stretch of time on their computer, as one \
    timesheet entry, from the windows they had in front, the longest first, what was seen \
    on their screen and the text read on it. Say what the work was, not which apps were used. \
    Use only what is given.
    """

    func summarizePeriod(in period: Period) async throws -> Summary {
        let e: GeneratedPeriod = try await generate(instructions: Self.periodInstructions) { prompt(period) }
        // Only keep names that actually appear in the input.
        let given = period.windows.map { $0.title + "\n" + $0.location }.joined(separator: "\n") + "\n" +
            period.hints.joined(separator: "\n") + "\n" + period.text
        func named(_ s: String) -> String {
            let s = s.trimmingCharacters(in: .whitespacesAndNewlines)
            return s.count <= 60 && given.range(of: s, options: .caseInsensitive) != nil ? s : ""
        }
        // Prefer the longest window's ticket and repo over the OCR text.
        let shown = period.windows.map { Shown(app: $0.app, title: $0.title, location: $0.location, text: "", image: "") }
        var ref = shown.lazy.map(reference).first { !$0.isEmpty } ?? ""
        if ref.isEmpty { ref = reference(Shown(app: "", title: "", location: "", text: period.text, image: "")) }
        var project = period.windows.lazy.compactMap { self.repository($0.location) }.first ?? named(e.project)
        if project == ref { project = "" }
        var description = e.description.trimmingCharacters(in: .whitespacesAndNewlines)
        if description.isEmpty, let w = period.windows.first {
            description = w.title.isEmpty ? w.app : w.title
        }
        return Summary(client: named(e.client), project: project, reference: ref,
                       activity: Activity(rawValue: e.activity) ?? .other, description: description, hint: "")
    }

    /// Runs a generation, mapping errors to the module's.
    private func generate<T: Generable>(instructions: String,
                                        @PromptBuilder _ content: () throws -> Prompt) async throws -> T {
        try ready()
        let session = LanguageModelSession(model: model, instructions: instructions)
        do {
            return try await session.respond(generating: T.self, options: GenerationOptions(sampling: .greedy),
                                             prompt: content).content
        } catch LanguageModelSession.GenerationError.rateLimited, LanguageModelSession.GenerationError.concurrentRequests {
            throw AppleError.busy
        } catch LanguageModelSession.GenerationError.assetsUnavailable {
            throw AppleError.notReady
        } catch LanguageModelSession.GenerationError.guardrailViolation,
                LanguageModelSession.GenerationError.refusal,
                LanguageModelSession.GenerationError.unsupportedLanguageOrLocale,
                LanguageModelSession.GenerationError.exceededContextWindowSize {
            throw AppleError.declined
        } catch {
            // macOS 27 errors, thrown by prompts with images.
            if #available(macOS 27, *), let e = error as? LanguageModelError {
                switch e {
                case .rateLimited: throw AppleError.busy
                case .guardrailViolation, .refusal, .unsupportedLanguageOrLocale, .contextSizeExceeded,
                     .unsupportedTranscriptContent:
                    throw AppleError.declined
                default: break
                }
            }
            throw error
        }
    }

    /// Ticket or PR number, matched by shape. Window title first.
    func reference(_ s: Shown) -> String {
        if let m = s.location.firstMatch(of: #/\/(?:pull|issues|merge_requests)\/(\d+)/#) { return "#" + m.1 }
        for source in [s.title, s.location, s.text] {
            if let m = source.firstMatch(of: #/\b[A-Z][A-Z0-9]{1,9}-\d{1,6}\b/#) { return String(m.0) }
        }
        for source in [s.title, s.text] {
            if let m = source.firstMatch(of: #/(?:^|[\s(])(#\d{1,6})\b/#) { return String(m.1) }
        }
        return ""
    }

    /// Repository from a GitHub, GitLab or Bitbucket URL.
    func repository(_ location: String) -> String? {
        guard let url = URL(string: location), let host = url.host(),
              ["github.com", "gitlab.com", "bitbucket.org"].contains(host) else { return nil }
        let parts = url.pathComponents.filter { $0 != "/" }
        return parts.count >= 2 ? parts[1] : nil
    }

    /// App, title and URL. Falls back to some OCR text if there's no title or
    /// URL.
    private func prompt(_ s: Shown) -> String {
        var p = "App: \(s.app)\n"
        if !s.title.isEmpty { p += "Window title: \(s.title)\n" }
        if !s.location.isEmpty { p += "Address: \(s.location)\n" }
        if s.title.isEmpty && s.location.isEmpty { p += "Screen text:\n" + String(s.text.prefix(1500)) }
        return p
    }

    /// Windows with minutes, then the OCR text.
    private func prompt(_ p: Period) -> String {
        var out = "Windows in front:\n"
        for w in p.windows {
            var line = "- \(w.app)"
            if !w.title.isEmpty { line += ": \(w.title)" }
            if !w.location.isEmpty { line += " (\(w.location))" }
            out += line + ", \(max(1, w.captures / 2)) min\n"
        }
        if !p.hints.isEmpty { out += "Seen on screen:\n" + p.hints.map { "- " + $0 + "\n" }.joined() }
        if !p.text.isEmpty { out += "Screen text:\n" + p.text }
        return out
    }
}

/// Capture summary with an image hint.
@available(macOS 26, *)
@Generable
struct GeneratedSeenSummary {
    @Guide(description: "A short, plain summary of what the person is doing, from the window title, web address and screenshot. At most 12 words.")
    var description: String
    @Guide(description: "The kind of work.", .anyOf(Activity.allCases.map(\.rawValue)))
    var activity: String
    @Guide(description: "The project, repository or document the title or address names. Otherwise empty.")
    var project: String
    @Guide(description: "The client company the title or address names. Otherwise empty.")
    var client: String
    @Guide(description: "What the screenshot shows, in one plain sentence: the kind of screen and what is on it. At most 20 words.")
    var hint: String
}

@available(macOS 26, *)
@Generable
struct GeneratedPeriod {
    @Guide(description: "What the person worked on, as a timesheet line: the task, not the apps. At most 15 words.")
    var description: String
    @Guide(description: "The main kind of work.", .anyOf(Activity.allCases.map(\.rawValue)))
    var activity: String
    @Guide(description: "The project, repository or document worked on most, as the windows or screen name it. Otherwise empty.")
    var project: String
    @Guide(description: "The client company the work was for, as the windows or screen name it. Otherwise empty.")
    var client: String
}
#endif
