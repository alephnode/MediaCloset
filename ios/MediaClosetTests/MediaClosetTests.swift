//
//  MediaClosetTests.swift
//  MediaClosetTests
//
//  Unit tests for pure logic: version comparison, color parsing, model decoding,
//  build configuration, and token storage. None of them use the network or the Keychain.
//

import Foundation
import os
import Security
import SwiftUI
import Testing
@testable import MediaCloset

// MARK: - Version comparison

@Suite("VersionGateManager.isVersionSupported")
struct VersionComparisonTests {
    struct Case: CustomTestStringConvertible, Sendable {
        let current: String
        let minimum: String
        let supported: Bool
        var testDescription: String { "\(current) vs minimum \(minimum) → \(supported)" }
    }

    @Test("Major, minor and patch are compared in order", arguments: [
        Case(current: "2.0.0", minimum: "1.9.9", supported: true),
        Case(current: "1.0.0", minimum: "2.0.0", supported: false),
        Case(current: "1.3.0", minimum: "1.2.9", supported: true),
        Case(current: "1.2.0", minimum: "1.3.0", supported: false),
        Case(current: "1.2.4", minimum: "1.2.3", supported: true),
        Case(current: "1.2.3", minimum: "1.2.4", supported: false),
        Case(current: "1.10.0", minimum: "1.9.0", supported: true), // numeric, not lexical
    ])
    func ordering(_ c: Case) {
        #expect(VersionGateManager.isVersionSupported(c.current, minimum: c.minimum) == c.supported)
    }

    @Test("Equal versions are supported", arguments: ["1.0.0", "0.0.1", "10.20.30"])
    func equal(_ version: String) {
        #expect(VersionGateManager.isVersionSupported(version, minimum: version))
    }

    @Test("Missing components count as zero", arguments: [
        Case(current: "1", minimum: "1.0.0", supported: true),
        Case(current: "1.0.0", minimum: "1", supported: true),
        Case(current: "1.2", minimum: "1.2.0", supported: true),
        Case(current: "1.2", minimum: "1.2.1", supported: false),
        Case(current: "1.2.1", minimum: "1.2", supported: true),
    ])
    func missingComponents(_ c: Case) {
        #expect(VersionGateManager.isVersionSupported(c.current, minimum: c.minimum) == c.supported)
    }

    @Test("Non-numeric components are dropped", arguments: [
        Case(current: "", minimum: "", supported: true),
        Case(current: "", minimum: "1.0.0", supported: false),
        Case(current: "1.0.0", minimum: "", supported: true),
        Case(current: "abc", minimum: "0.0.1", supported: false),
        Case(current: "1.0.0-beta", minimum: "1.0.0", supported: true), // "0-beta" is dropped → 1.0
        Case(current: "1.x.5", minimum: "1.4", supported: true),        // reads as 1.5
    ])
    func malformed(_ c: Case) {
        #expect(VersionGateManager.isVersionSupported(c.current, minimum: c.minimum) == c.supported)
    }
}

// MARK: - Vinyl colors

@Suite("VinylColor")
struct VinylColorTests {
    @Test("Single keywords map to their color", arguments: [
        ("Red", Color.red),
        ("BLUE", Color.blue),
        ("Translucent Green", Color.green),
        ("Purple marble", Color.purple),
        ("grey", Color.gray),
        ("gray", Color.gray),
    ])
    func singleKeyword(_ description: String, _ expected: Color) {
        #expect(VinylColor.extractColors(from: description) == [expected])
    }

    @Test func twoColorsInMapOrder() {
        // The map lists black before red, so black comes first regardless of position.
        #expect(VinylColor.extractColors(from: "Red with Black Splatter") == [
            Color(red: 0.10, green: 0.10, blue: 0.10), .red,
        ])
    }

    @Test func atMostTwoColors() {
        #expect(VinylColor.extractColors(from: "Red, white and blue tri-color").count == 2)
    }

    @Test("More specific names win over overlapping ones", arguments: [
        ("Navy Blue", [Color(red: 0.0, green: 0.0, blue: 0.50), Color.blue]),
        ("Royal Blue", [Color(red: 0.25, green: 0.41, blue: 0.88)]),
        ("Baby Blue", [Color(red: 0.54, green: 0.81, blue: 0.94)]),
    ])
    func specificBeforeGeneric(_ description: String, _ expected: [Color]) {
        #expect(VinylColor.extractColors(from: description) == expected)
    }

    @Test("Unknown or empty descriptions give no colors", arguments: ["", "Splatter", "Picture disc"])
    func noMatch(_ description: String) {
        #expect(VinylColor.extractColors(from: description).isEmpty)
        #expect(VinylColor.primaryColor(from: description) == nil)
    }

    @Test func primaryColorIsFirstMatch() {
        #expect(VinylColor.primaryColor(from: "Orange and Yellow") == .orange)
    }
}

// MARK: - Model decoding

@Suite("Model decoding")
struct ModelDecodingTests {
    private func decode<T: Decodable>(_ type: T.Type, _ json: String) throws -> T {
        try JSONDecoder().decode(type, from: Data(json.utf8))
    }

    @Test func authUser() throws {
        let user = try decode(AuthUser.self, """
        {"id": "u1", "email": "a@example.com", "createdAt": "2025-01-01T00:00:00Z", "updatedAt": null}
        """)
        #expect(user == AuthUser(id: "u1", email: "a@example.com", createdAt: "2025-01-01T00:00:00Z", updatedAt: nil))
    }

    @Test func albumConnection() throws {
        let connection = try decode(AlbumConnection.self, """
        {
          "items": [
            {"id": "a1", "artist": "Boards of Canada", "album": "Geogaddi", "year": 2002,
             "label": "Warp", "color_variants": ["Black", "Red Splatter"], "genres": ["Electronic"],
             "coverUrl": "https://example.com/a1.jpg", "size": 12,
             "createdAt": "2025-01-01", "updatedAt": "2025-01-02"},
            {"id": "a2", "artist": "Unknown", "album": "Untitled", "year": null, "label": null,
             "color_variants": null, "genres": null, "coverUrl": null, "size": null,
             "createdAt": null, "updatedAt": null}
          ],
          "pageInfo": {"hasNextPage": true, "totalCount": 42}
        }
        """)
        #expect(connection.pageInfo.hasNextPage)
        #expect(connection.pageInfo.totalCount == 42)
        try #require(connection.items.count == 2)

        let first = connection.items[0]
        #expect(first.album == "Geogaddi")
        #expect(first.year == 2002)
        #expect(first.size == 12)
        #expect(first.colorVariants == ["Black", "Red Splatter"])
        #expect(first.genres == ["Electronic"])

        let second = connection.items[1]
        #expect(second.year == nil)
        #expect(second.colorVariants == [])
        #expect(second.genres == nil)
    }

    @Test func albumWithOmittedOptionalFields() throws {
        let connection = try decode(AlbumConnection.self, """
        {"items": [{"id": "a1", "artist": "A", "album": "B"}], "pageInfo": {"hasNextPage": false, "totalCount": 1}}
        """)
        let item = try #require(connection.items.first)
        #expect(item.colorVariants.isEmpty)
        #expect(item.coverUrl == nil)
    }

    @Test func movieConnection() throws {
        let connection = try decode(MovieConnection.self, """
        {
          "items": [{"id": "m1", "title": "Alien", "director": "Ridley Scott", "year": 1979,
                     "genre": "Sci-Fi", "coverUrl": null, "createdAt": "2025-01-01", "updatedAt": null}],
          "pageInfo": {"hasNextPage": false, "totalCount": 1}
        }
        """)
        let movie = try #require(connection.items.first)
        #expect(movie.title == "Alien")
        #expect(movie.director == "Ridley Scott")
        #expect(movie.year == 1979)
        #expect(movie.coverUrl == nil)
        #expect(!connection.pageInfo.hasNextPage)
    }

    @Test func cassetteConnection() throws {
        let connection = try decode(CassetteConnection.self, """
        {
          "items": [{"id": "c1", "artist": "Sonic Youth", "album": "Daydream Nation", "year": 1988,
                     "label": "Enigma", "genres": ["Rock"], "coverUrl": null, "tapeType": "Chrome",
                     "createdAt": null, "updatedAt": null}],
          "pageInfo": {"hasNextPage": false, "totalCount": 1}
        }
        """)
        let cassette = try #require(connection.items.first)
        #expect(cassette.tapeType == "Chrome")
        #expect(cassette.genres == ["Rock"])
    }

    @Test func emptyConnection() throws {
        let connection = try decode(MovieConnection.self, """
        {"items": [], "pageInfo": {"hasNextPage": false, "totalCount": 0}}
        """)
        #expect(connection.items.isEmpty)
        #expect(connection.pageInfo.totalCount == 0)
    }

    @Test func missingRequiredFieldThrows() {
        #expect(throws: DecodingError.self) {
            try decode(AlbumConnection.self, """
            {"items": [{"id": "a1", "album": "No artist"}], "pageInfo": {"hasNextPage": false, "totalCount": 1}}
            """)
        }
    }

    @Test func graphQLEnvelope() throws {
        struct Payload: Decodable { let userMoviesPaginated: MovieConnection }
        let response = try decode(MediaClosetAPIClient.GraphQLResponse<Payload>.self, """
        {"data": {"userMoviesPaginated": {"items": [], "pageInfo": {"hasNextPage": false, "totalCount": 0}}}}
        """)
        #expect(response.data?.userMoviesPaginated.items.isEmpty == true)
        #expect(response.errors == nil)
    }

    @Test func graphQLErrors() throws {
        struct Payload: Decodable { let me: AuthUser? }
        let response = try decode(MediaClosetAPIClient.GraphQLResponse<Payload>.self, """
        {"data": null, "errors": [{"message": "unauthorized", "path": ["me"]}]}
        """)
        #expect(response.data == nil)
        let error = try #require(response.errors?.first)
        #expect(error.message == "unauthorized")
        #expect(error.path == ["me"])
    }

    @Test func appVersionConfig() throws {
        let config = try decode(MediaClosetAPIClient.AppVersionConfig.self, """
        {"minimumIOSVersion": "1.2.0", "updateMessage": "Please update", "forceUpdate": true,
         "storeURL": "https://apps.apple.com/app/id0"}
        """)
        #expect(config.minimumIOSVersion == "1.2.0")
        #expect(config.forceUpdate)
    }

    @Test("Sort enums use the API's raw values", arguments: [
        (SortField.createdAt, "CREATED_AT"), (.title, "TITLE"), (.artist, "ARTIST"), (.year, "YEAR"),
    ])
    func sortFieldRawValues(_ field: SortField, _ raw: String) throws {
        #expect(field.rawValue == raw)
        #expect(try decode([SortField].self, "[\"\(raw)\"]") == [field])
    }

    @Test("Vinyl size maps to a picker option", arguments: [
        (7, VinylSizeOption.seven), (10, .ten), (12, .twelve), (5, .other), (nil, .twelve),
    ] as [(Int?, VinylSizeOption)])
    func vinylSize(_ size: Int?, _ option: VinylSizeOption) {
        #expect(VinylSizeOption.from(size: size) == option)
    }
}

// MARK: - Secrets

@Suite("SecretsManager")
struct SecretsManagerTests {
    private func manager(endpoint: Any? = "https://api.example.com/query", key: Any? = "key") -> SecretsManager {
        var info: [String: Any] = [:]
        info[SecretsManager.endpointInfoKey] = endpoint
        info[SecretsManager.apiKeyInfoKey] = key
        return SecretsManager(infoDictionary: info)
    }

    @Test func validConfiguration() {
        let secrets = manager()
        #expect(secrets.mediaClosetAPIEndpoint == URL(string: "https://api.example.com/query"))
        #expect(secrets.mediaClosetAPIKey == "key")
        #expect(secrets.isConfigured)
        #expect(secrets.secretsStatus == ["apiEndpoint": true, "apiKey": true])
        #expect(secrets.configurationHelp == "API configuration OK.")
    }

    @Test func httpEndpointIsAccepted() {
        #expect(manager(endpoint: "http://localhost:8080/query").mediaClosetAPIEndpoint != nil)
    }

    @Test func whitespaceIsTrimmed() {
        let secrets = manager(endpoint: "  https://api.example.com/query\n", key: "\t key \n")
        #expect(secrets.mediaClosetAPIEndpoint?.absoluteString == "https://api.example.com/query")
        #expect(secrets.mediaClosetAPIKey == "key")
    }

    @Test("Empty, blank and unexpanded values count as missing", arguments: [
        "", "   ", "$(MEDIACLOSET_API_ENDPOINT)",
    ])
    func missingEndpointValues(_ raw: String) {
        let secrets = manager(endpoint: raw)
        #expect(secrets.mediaClosetAPIEndpoint == nil)
        #expect(!secrets.isConfigured)
        #expect(secrets.configurationHelp.contains("MEDIACLOSET_API_ENDPOINT is not set."))
    }

    @Test func unexpandedKeyIsMissing() {
        let secrets = manager(key: "$(MEDIACLOSET_API_KEY)")
        #expect(secrets.mediaClosetAPIKey == nil)
        #expect(secrets.configurationHelp.contains("MEDIACLOSET_API_KEY is not set."))
    }

    @Test func missingKeys() {
        let secrets = SecretsManager(infoDictionary: [:])
        #expect(!secrets.isConfigured)
        #expect(secrets.secretsStatus == ["apiEndpoint": false, "apiKey": false])
        #expect(secrets.configurationHelp.contains("MEDIACLOSET_API_ENDPOINT is not set."))
        #expect(secrets.configurationHelp.contains("MEDIACLOSET_API_KEY is not set."))
    }

    @Test func nonStringValueIsMissing() {
        #expect(manager(endpoint: 42).mediaClosetAPIEndpoint == nil)
    }

    @Test func urlCutOffAtComment() {
        let secrets = manager(endpoint: "https:")
        #expect(secrets.mediaClosetAPIEndpoint == nil)
        #expect(secrets.configurationHelp.contains("the URL was cut off at \"//\""))
        #expect(secrets.configurationHelp.contains("https:/$()/host/query"))
    }

    @Test("Non-http(s) or host-less URLs are rejected", arguments: [
        "ftp://api.example.com/query", "file:///tmp/query", "api.example.com/query", "https:///query",
    ])
    func invalidEndpoint(_ raw: String) {
        let secrets = manager(endpoint: raw)
        #expect(secrets.mediaClosetAPIEndpoint == nil)
        #expect(secrets.configurationHelp.contains("MEDIACLOSET_API_ENDPOINT is not a valid http(s) URL."))
    }
}

// MARK: - Token storage

/// In-memory stand-in for the Keychain that reports the same statuses.
/// `TokenStore` is `Sendable`, so the state sits behind a lock.
final class InMemoryTokenStore: TokenStore {
    private struct State {
        var items: [String: Data] = [:]
        var addStatus: OSStatus = errSecSuccess
    }

    private let state = OSAllocatedUnfairLock(initialState: State())

    var items: [String: Data] {
        state.withLock { $0.items }
    }

    var addStatus: OSStatus {
        get { state.withLock { $0.addStatus } }
        set { state.withLock { $0.addStatus = newValue } }
    }

    func add(_ data: Data, account: String) -> OSStatus {
        state.withLock { state in
            guard state.addStatus == errSecSuccess else { return state.addStatus }
            guard state.items[account] == nil else { return errSecDuplicateItem }
            state.items[account] = data
            return errSecSuccess
        }
    }

    func data(account: String) -> Data? {
        state.withLock { $0.items[account] }
    }

    func delete(account: String) -> OSStatus {
        state.withLock { state in
            state.items.removeValue(forKey: account) == nil ? errSecItemNotFound : errSecSuccess
        }
    }
}

@Suite("TokenManager")
struct TokenManagerTests {
    let store = InMemoryTokenStore()
    var tokens: TokenManager { TokenManager(store: store) }

    @Test func startsEmpty() {
        #expect(tokens.getToken() == nil)
        #expect(!tokens.hasToken)
        #expect(tokens.getUserId() == nil)
        #expect(tokens.getUserEmail() == nil)
    }

    @Test func savesAndReadsToken() {
        #expect(tokens.saveToken("jwt.one"))
        #expect(tokens.getToken() == "jwt.one")
        #expect(tokens.hasToken)
    }

    @Test func savingReplacesExistingValues() {
        let tokens = self.tokens
        #expect(tokens.saveToken("old"))
        #expect(tokens.saveToken("new"))
        #expect(tokens.getToken() == "new")

        #expect(tokens.saveUserId("u1"))
        #expect(tokens.saveUserId("u2"))
        #expect(tokens.getUserId() == "u2")

        #expect(tokens.saveUserEmail("a@example.com"))
        #expect(tokens.saveUserEmail("b@example.com"))
        #expect(tokens.getUserEmail() == "b@example.com")
    }

    @Test func deleteTokenSucceedsWhetherOrNotPresent() {
        #expect(tokens.deleteToken())
        tokens.saveToken("jwt")
        #expect(tokens.deleteToken())
        #expect(!tokens.hasToken)
    }

    @Test func clearAllRemovesEverything() {
        let tokens = self.tokens
        tokens.saveToken("jwt")
        tokens.saveUserId("u1")
        tokens.saveUserEmail("a@example.com")

        tokens.clearAll()

        #expect(store.items.isEmpty)
        #expect(tokens.getToken() == nil)
        #expect(tokens.getUserId() == nil)
        #expect(tokens.getUserEmail() == nil)
    }

    @Test func saveReportsStoreFailure() {
        store.addStatus = errSecInteractionNotAllowed
        #expect(!tokens.saveToken("jwt"))
        #expect(!tokens.saveUserId("u1"))
        #expect(!tokens.saveUserEmail("a@example.com"))
    }

    @Test func usesSeparateAccounts() {
        let tokens = self.tokens
        tokens.saveToken("jwt")
        tokens.saveUserId("u1")
        tokens.saveUserEmail("a@example.com")
        #expect(Set(store.items.keys) == ["jwt_token", "user_id", "user_email"])
    }
}

// MARK: - User-facing errors

@Suite("User-facing error text")
struct UserFacingErrorTests {
    private struct Payload: Decodable { let me: AuthUser? }

    /// The text a screen shows for `error`.
    private func shown(_ error: Error) -> String { error.localizedDescription }

    /// The error `decodeResult` throws for a response, described as its case
    /// (e.g. "httpError(statusCode: 401)"), or nil if decoding succeeds.
    private func decodeError(_ json: String, status: Int? = 200) -> String? {
        do {
            let _: Payload = try MediaClosetAPIClient.decodeResult(data: Data(json.utf8), statusCode: status)
            return nil
        } catch let error as MediaClosetAPIError {
            if case .parsingError = error { return "parsingError" }
            return String(describing: error)
        } catch {
            return "unexpected \(error)"
        }
    }

    @Test func neverShowsTheGenericCocoaMessage() {
        let errors: [Error] = [
            MediaClosetAPIError.configurationError("missing"),
            MediaClosetAPIError.networkError(URLError(.notConnectedToInternet)),
            MediaClosetAPIError.networkError(CocoaError(.fileReadUnknown)),
            MediaClosetAPIError.parsingError("bad json"),
            MediaClosetAPIError.noData,
            MediaClosetAPIError.notAuthenticated,
            MediaClosetAPIError.rateLimited,
            MediaClosetAPIError.httpError(statusCode: 418),
            MediaClosetAPIError.graphQLErrors([]),
            AuthManager.AuthError.requestFailed(""),
            AuthManager.AuthError.verificationFailed(""),
            AuthManager.AuthError.noToken,
            AuthManager.AuthError.networkError(URLError(.timedOut)),
            ImageUploadError.compressionFailed,
            ImageUploadError.uploadFailed(statusCode: 500),
            ImageUploadError.invalidResponse,
        ]
        for error in errors {
            let text = shown(error)
            #expect(!text.isEmpty)
            #expect(!text.contains("operation couldn"), "\(error) shows \(text)")
            #expect(!text.contains("error "), "\(error) shows \(text)")
        }
    }

    @Test("Network failures explain what to do", arguments: [
        (URLError.Code.notConnectedToInternet, "offline"),
        (.networkConnectionLost, "offline"),
        (.timedOut, "took too long"),
        (.cannotFindHost, "Couldn't reach MediaCloset"),
        (.secureConnectionFailed, "Couldn't reach MediaCloset"),
    ])
    func network(_ code: URLError.Code, _ expected: String) {
        #expect(shown(MediaClosetAPIError.networkError(URLError(code))).contains(expected))
    }

    @Test func sessionExpired() {
        #expect(shown(MediaClosetAPIError.notAuthenticated) == MediaClosetAPIError.sessionExpiredMessage)
        for message in ["not authenticated", "authentication required", "unauthorized"] {
            #expect(shown(MediaClosetAPIError.graphQLErrors([message])) == MediaClosetAPIError.sessionExpiredMessage)
        }
    }

    @Test func rateLimited() {
        #expect(shown(MediaClosetAPIError.rateLimited) == MediaClosetAPIError.rateLimitedMessage)
        #expect(shown(MediaClosetAPIError.httpError(statusCode: 429)) == MediaClosetAPIError.rateLimitedMessage)
    }

    @Test("HTTP statuses map to plain text", arguments: [
        (401, "update"), (403, "update"), (500, "having trouble"), (503, "having trouble"), (404, "Something went wrong"),
    ])
    func httpStatus(_ status: Int, _ expected: String) {
        #expect(shown(MediaClosetAPIError.httpError(statusCode: status)).contains(expected))
    }

    @Test func serverMessagesAreShownCapitalized() {
        #expect(shown(MediaClosetAPIError.graphQLErrors(["invalid or expired login code"])) == "Invalid or expired login code")
        #expect(shown(MediaClosetAPIError.graphQLErrors(["", " too many failed attempts, please request a new login code "]))
                == "Too many failed attempts, please request a new login code")
        #expect(shown(MediaClosetAPIError.graphQLErrors(["  "])) == MediaClosetAPIError.unknownMessage)
    }

    @Test func authErrorsShowTheAPIMessage() {
        #expect(shown(AuthManager.AuthError.verificationFailed("invalid or expired login code")) == "Invalid or expired login code")
        #expect(shown(AuthManager.AuthError.requestFailed("Failed to request login code: too many login code requests, please try again later"))
                == "Failed to request login code: too many login code requests, please try again later")
        #expect(shown(AuthManager.AuthError.networkError(MediaClosetAPIError.rateLimited)) == MediaClosetAPIError.rateLimitedMessage)
    }

    @Test func decodeMapsResponses() {
        #expect(decodeError(#"{"error":"Rate limit exceeded. Maximum 100 requests per minute."}"#, status: 429) == "rateLimited")
        #expect(decodeError(#"{"error":"Invalid API key"}"#, status: 401) == "httpError(statusCode: 401)")
        #expect(decodeError("<html>Bad Gateway</html>", status: 502) == "httpError(statusCode: 502)")
        #expect(decodeError(#"{"data": null, "errors": [{"message": "too many failed attempts"}]}"#)
                == #"graphQLErrors(["too many failed attempts"])"#)
        #expect(decodeError(#"{"errors": [{"message": "Cannot query field"}]}"#, status: 422)
                == #"graphQLErrors(["Cannot query field"])"#)
        #expect(decodeError(#"{"data": null}"#) == "noData")
        #expect(decodeError("not json") == "parsingError")
        #expect(decodeError(#"{"data": {"me": null}}"#) == nil)
    }
}
