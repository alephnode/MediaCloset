//
//  Services/AuthManager.swift
//  MediaCloset
//
//  Central authentication state management
//

import Foundation
import os
import SwiftUI

/// Represents the current authentication state of the app
enum AuthState: Equatable {
    case unknown        // Initial state, checking for stored token
    case unauthenticated // No valid token, show welcome/login
    case authenticated   // Valid token, show main app
}

/// Central manager for authentication state
/// Observed by the app to determine which view to show
@MainActor
final class AuthManager: ObservableObject {
    static let shared = AuthManager()
    
    @Published private(set) var authState: AuthState = .unknown
    @Published private(set) var currentUser: AuthUser?
    @Published private(set) var isLoading = false
    @Published var errorMessage: String?
    
    private let tokenManager = TokenManager.shared
    
    private init() {}
    
    // MARK: - Public Methods
    
    /// Checks authentication status on app launch
    /// Validates stored token with the backend
    func checkAuthStatus() async {
        guard tokenManager.hasToken else {
            authState = .unauthenticated
            return
        }
        
        isLoading = true
        defer { isLoading = false }
        
        // Validate token by calling the `me` query
        do {
            let user = try await MediaClosetAPIClient.shared.fetchCurrentUser()
            if let user = user {
                currentUser = user
                authState = .authenticated
                
                Logger.auth.debug("Token valid, user: \(user.email, privacy: .private)")
            } else {
                // Token invalid or expired
                await logout()
            }
        } catch {
            Logger.auth.error("Token validation failed: \(String(describing: error), privacy: .private)")
            // Token invalid, clear it
            await logout()
        }
    }
    
    /// Requests a login code to be sent to the email
    /// - Parameter email: User's email address
    /// - Returns: Success message or throws error
    func requestLoginCode(email: String) async throws -> String {
        isLoading = true
        errorMessage = nil
        defer { isLoading = false }
        
        let response = try await MediaClosetAPIClient.shared.requestLoginCode(email: email)
        
        if response.success {
            return response.message ?? "Login code sent to your email"
        } else {
            let error = response.error ?? "Failed to send login code"
            errorMessage = error
            throw AuthError.requestFailed(error)
        }
    }
    
    /// Verifies the login code and completes authentication
    /// - Parameters:
    ///   - email: User's email address
    ///   - code: 6-digit verification code
    func verifyLoginCode(email: String, code: String) async throws {
        isLoading = true
        errorMessage = nil
        defer { isLoading = false }
        
        let response = try await MediaClosetAPIClient.shared.verifyLoginCode(email: email, code: code)
        
        guard response.success else {
            let error = response.error ?? "Invalid or expired code"
            errorMessage = error
            throw AuthError.verificationFailed(error)
        }
        
        guard let token = response.token else {
            errorMessage = "No token received"
            throw AuthError.noToken
        }
        
        // Store token and user info
        tokenManager.saveToken(token)
        
        if let user = response.user {
            currentUser = user
            tokenManager.saveUserId(user.id)
            tokenManager.saveUserEmail(user.email)
        }
        
        Logger.auth.info("Login successful for: \(email, privacy: .private)")
    }
    
    /// Sets the auth state to authenticated (called after success animation)
    func completeAuthentication() {
        authState = .authenticated
    }
    
    /// Logs out the current user and returns to welcome screen
    func logout() async {
        tokenManager.clearAll()
        currentUser = nil
        authState = .unauthenticated
        
        Logger.auth.info("User logged out")
    }
    
    // MARK: - Error Types
    
    enum AuthError: LocalizedError {
        case requestFailed(String)
        case verificationFailed(String)
        case noToken
        case networkError(Error)
        
        /// The API's `error` messages for login are client-safe (for example
        /// "invalid or expired login code" or the lockout messages), so they
        /// are shown as-is, only capitalized.
        var errorDescription: String? {
            switch self {
            case .requestFailed(let message):
                return Self.displayText(message, fallback: "Couldn't send a login code. Please try again.")
            case .verificationFailed(let message):
                return Self.displayText(message, fallback: "That code didn't work. Please try again.")
            case .noToken:
                return "Sign-in failed. Please try again."
            case .networkError(let error):
                if error is MediaClosetAPIError {
                    return error.localizedDescription
                }
                return MediaClosetAPIError.networkError(error).localizedDescription
            }
        }

        private static func displayText(_ message: String, fallback: String) -> String {
            let text = MediaClosetAPIError.userFacingMessage(message)
            return text.isEmpty ? fallback : text
        }
    }
}
