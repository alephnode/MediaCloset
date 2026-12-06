//
//  SecretsManager.swift
//  MediaCloset
//
//  Created by Stephen Ward on 10/19/25.
//

import Foundation
import os
import Security

/// Provides the MediaCloset API endpoint and key that the build embeds in Info.plist.
///
/// Values come from build settings: `Configs/Development.xcconfig` (Debug) and
/// `Configs/Production.xcconfig` (Release), which include the gitignored
/// `Local.secrets.xcconfig` / `Production.secrets.xcconfig`. See SECRETS_SETUP.md.
///
/// There is deliberately no other source: no Keychain copy, no scheme environment
/// variables, no localhost fallback. What you build is what the app uses.
nonisolated final class SecretsManager: Sendable {
    static let shared: SecretsManager = {
        let manager = SecretsManager()
        manager.removeLegacyKeychainItems()
        if !manager.isConfigured {
            Logger.secrets.error("\(manager.configurationHelp, privacy: .private)")
        }
        return manager
    }()

    static let endpointInfoKey = "MEDIACLOSET_API_ENDPOINT"
    static let apiKeyInfoKey = "MEDIACLOSET_API_KEY"

    /// The string values of the Info.plist. Only strings can hold the settings, so other values are dropped.
    private let infoStrings: [String: String]

    /// - Parameter infoDictionary: The Info.plist values to read. Tests pass their own.
    init(infoDictionary: [String: Any] = Bundle.main.infoDictionary ?? [:]) {
        self.infoStrings = infoDictionary.compactMapValues { $0 as? String }
    }

    // MARK: - Values

    /// The MediaCloset API endpoint, or `nil` if it's missing or not an http(s) URL with a host.
    var mediaClosetAPIEndpoint: URL? {
        guard let raw = value(for: Self.endpointInfoKey),
              let url = URL(string: raw),
              let scheme = url.scheme?.lowercased(),
              scheme == "http" || scheme == "https",
              let host = url.host, !host.isEmpty else {
            return nil
        }
        return url
    }

    /// The MediaCloset API key, or `nil` if it's missing.
    var mediaClosetAPIKey: String? {
        value(for: Self.apiKeyInfoKey)
    }

    /// Whether both the endpoint and the key are available.
    var isConfigured: Bool {
        mediaClosetAPIEndpoint != nil && mediaClosetAPIKey != nil
    }

    /// Which values are available (for debug screens and logs; never contains the values).
    var secretsStatus: [String: Bool] {
        [
            "apiEndpoint": mediaClosetAPIEndpoint != nil,
            "apiKey": mediaClosetAPIKey != nil,
        ]
    }

    /// Explains what's wrong with the configuration, or confirms it's fine.
    var configurationHelp: String {
        var problems: [String] = []

        let rawEndpoint = value(for: Self.endpointInfoKey)
        if rawEndpoint == nil {
            problems.append("MEDIACLOSET_API_ENDPOINT is not set.")
        } else if mediaClosetAPIEndpoint == nil {
            if let raw = rawEndpoint, raw.hasSuffix(":") {
                problems.append("MEDIACLOSET_API_ENDPOINT is \"\(raw)\": the URL was cut off at \"//\", which starts a comment in xcconfig files. Write it as https:/$()/host/query.")
            } else {
                problems.append("MEDIACLOSET_API_ENDPOINT is not a valid http(s) URL.")
            }
        }
        if mediaClosetAPIKey == nil {
            problems.append("MEDIACLOSET_API_KEY is not set.")
        }

        guard !problems.isEmpty else { return "API configuration OK." }

        return (["API configuration problem:"] + problems.map { "• \($0)" } + [
            "Debug builds read Configs/Local.secrets.xcconfig; Release builds read Configs/Production.secrets.xcconfig.",
            "See SECRETS_SETUP.md, then rebuild.",
        ]).joined(separator: "\n")
    }

    // MARK: - Private

    /// Returns a trimmed, non-empty Info.plist string that isn't an unexpanded `$(VAR)` reference.
    private func value(for key: String) -> String? {
        guard let raw = infoStrings[key] else { return nil }
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, !trimmed.hasPrefix("$(") else { return nil }
        return trimmed
    }

    /// Earlier versions copied the endpoint and key into the Keychain, and that copy took
    /// priority over the build configuration. Remove it so it can't shadow the current values.
    private func removeLegacyKeychainItems() {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: "com.alephnode.MediaCloset.Secrets",
        ]
        SecItemDelete(query as CFDictionary)
    }
}
