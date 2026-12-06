//
//  Services/Logger+MediaCloset.swift
//  MediaCloset
//

import Foundation
import os

/// Shared loggers for the app. Filter Console.app (or Xcode's console) by the
/// app's bundle identifier as the subsystem, and by category.
/// `Logger` is `Sendable`, so the loggers are usable from any isolation.
nonisolated extension Logger {
    private static let subsystem = Bundle.main.bundleIdentifier ?? "com.alephnode.MediaCloset"

    /// API requests and responses, data loading, version checks.
    static let networking = Logger(subsystem: subsystem, category: "networking")
    /// Login, logout, and token storage.
    static let auth = Logger(subsystem: subsystem, category: "auth")
    /// Build-time API configuration.
    static let secrets = Logger(subsystem: subsystem, category: "secrets")
    /// Image downloads, caching, and uploads.
    static let images = Logger(subsystem: subsystem, category: "images")
    /// Views: form saves, barcode lookups, camera.
    static let ui = Logger(subsystem: subsystem, category: "ui")
}
