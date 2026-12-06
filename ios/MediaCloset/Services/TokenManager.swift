//
//  Services/TokenManager.swift
//  MediaCloset
//
//  Secure JWT token storage using iOS Keychain
//

import Foundation
import os
import Security

/// Generic-password storage keyed by account name. `KeychainTokenStore` is the real
/// implementation; tests supply an in-memory one. Stores are shared across threads,
/// so they must be `Sendable` (the Keychain is thread-safe).
nonisolated protocol TokenStore: Sendable {
    /// Adds an item. Returns the Keychain status (`errSecSuccess` on success).
    func add(_ data: Data, account: String) -> OSStatus
    /// Returns the stored data, or nil if there is none.
    func data(account: String) -> Data?
    /// Deletes an item. Returns the Keychain status (`errSecItemNotFound` if absent).
    func delete(account: String) -> OSStatus
}

/// Stores items in the iOS Keychain under one service name.
nonisolated struct KeychainTokenStore: TokenStore {
    let serviceName: String

    func add(_ data: Data, account: String) -> OSStatus {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: serviceName,
            kSecAttrAccount as String: account,
            kSecValueData as String: data,
            kSecAttrAccessible as String: kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        ]
        return SecItemAdd(query as CFDictionary, nil)
    }

    func data(account: String) -> Data? {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: serviceName,
            kSecAttrAccount as String: account,
            kSecReturnData as String: true,
            kSecMatchLimit as String: kSecMatchLimitOne
        ]

        var result: AnyObject?
        let status = SecItemCopyMatching(query as CFDictionary, &result)
        guard status == errSecSuccess else { return nil }
        return result as? Data
    }

    func delete(account: String) -> OSStatus {
        let query: [String: Any] = [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: serviceName,
            kSecAttrAccount as String: account
        ]
        return SecItemDelete(query as CFDictionary)
    }
}

/// Manages secure storage and retrieval of JWT tokens using iOS Keychain
nonisolated final class TokenManager: Sendable {
    static let shared = TokenManager()

    private let tokenKey = "jwt_token"
    private let userIdKey = "user_id"
    private let userEmailKey = "user_email"

    private let store: TokenStore

    /// - Parameter store: Where items are kept. Defaults to the Keychain; tests pass their own.
    init(store: TokenStore = KeychainTokenStore(serviceName: "com.mediacloset.app")) {
        self.store = store
    }

    // MARK: - Token Management

    /// Saves the JWT token to Keychain
    /// - Parameter token: The JWT token to store
    /// - Returns: true if successful, false otherwise
    @discardableResult
    func saveToken(_ token: String) -> Bool {
        guard let data = token.data(using: .utf8) else { return false }

        // Delete any existing token first
        deleteToken()

        let status = store.add(data, account: tokenKey)

        if status != errSecSuccess {
            Logger.auth.error("Failed to save token: \(status, privacy: .public)")
        }

        return status == errSecSuccess
    }

    /// Retrieves the JWT token from Keychain
    /// - Returns: The stored JWT token, or nil if not found
    func getToken() -> String? {
        string(account: tokenKey)
    }

    /// Deletes the JWT token from Keychain
    @discardableResult
    func deleteToken() -> Bool {
        let status = store.delete(account: tokenKey)
        return status == errSecSuccess || status == errSecItemNotFound
    }

    /// Checks if a token exists in Keychain
    var hasToken: Bool {
        return getToken() != nil
    }

    // MARK: - User Info Storage

    /// Saves the user ID to Keychain
    @discardableResult
    func saveUserId(_ userId: String) -> Bool {
        guard let data = userId.data(using: .utf8) else { return false }

        deleteUserId()

        return store.add(data, account: userIdKey) == errSecSuccess
    }

    /// Retrieves the user ID from Keychain
    func getUserId() -> String? {
        string(account: userIdKey)
    }

    private func deleteUserId() {
        _ = store.delete(account: userIdKey)
    }

    /// Saves the user email to Keychain
    @discardableResult
    func saveUserEmail(_ email: String) -> Bool {
        guard let data = email.data(using: .utf8) else { return false }

        deleteUserEmail()

        return store.add(data, account: userEmailKey) == errSecSuccess
    }

    /// Retrieves the user email from Keychain
    func getUserEmail() -> String? {
        string(account: userEmailKey)
    }

    private func deleteUserEmail() {
        _ = store.delete(account: userEmailKey)
    }

    // MARK: - Clear All

    /// Clears all stored authentication data (token, user info)
    func clearAll() {
        deleteToken()
        deleteUserId()
        deleteUserEmail()

        Logger.auth.info("Cleared all authentication data")
    }

    // MARK: - Private

    private func string(account: String) -> String? {
        guard let data = store.data(account: account) else { return nil }
        return String(data: data, encoding: .utf8)
    }
}
