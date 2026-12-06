//
//  Networking/MediaClosetAPIClient.swift
//  MediaCloset
//
//  Created by Stephen Ward on 11/29/25.
//

import Foundation
import os

/// Errors that can occur when using the MediaCloset API.
/// `errorDescription` is shown to users, so it never contains technical detail;
/// the underlying cause is logged where the error is thrown.
nonisolated enum MediaClosetAPIError: LocalizedError {
    /// The app has no usable API endpoint (a build configuration problem).
    case configurationError(String)
    /// The request did not complete (offline, timeout, unreachable host, ...).
    case networkError(Error)
    /// The server answered with something the app could not decode.
    case parsingError(String)
    /// The server answered without data or errors.
    case noData
    /// There is no signed-in user, or the server no longer accepts the session.
    case notAuthenticated
    /// The server rejected the request with HTTP 429.
    case rateLimited
    /// The server answered with an unexpected HTTP status.
    case httpError(statusCode: Int)
    /// The API returned GraphQL errors. The API only sends client-safe messages
    /// (upstream failures are replaced by a generic message server-side).
    case graphQLErrors([String])

    var errorDescription: String? {
        switch self {
        case .configurationError:
            return "MediaCloset can't reach its server because the app isn't set up correctly. Please update the app."
        case .networkError(let error):
            return Self.networkMessage(for: error)
        case .parsingError, .noData:
            return "MediaCloset received an unexpected response from the server. Please try again, or update the app if this keeps happening."
        case .notAuthenticated:
            return Self.sessionExpiredMessage
        case .rateLimited:
            return Self.rateLimitedMessage
        case .httpError(let statusCode):
            switch statusCode {
            case 401, 403:
                return "The MediaCloset server didn't accept this version of the app. Please update to the latest version."
            case 429:
                return Self.rateLimitedMessage
            case 500...599:
                return "MediaCloset is having trouble right now. Please try again in a few minutes."
            default:
                return Self.unknownMessage
            }
        case .graphQLErrors(let messages):
            guard let message = messages.lazy.map(Self.userFacingMessage).first(where: { !$0.isEmpty }) else {
                return Self.unknownMessage
            }
            if Self.isSessionError(message) {
                return Self.sessionExpiredMessage
            }
            return message
        }
    }

    static let sessionExpiredMessage = "Your session has expired. Please sign in again."
    static let rateLimitedMessage = "Too many requests. Please wait a minute and try again."
    static let unknownMessage = "Something went wrong. Please try again."

    /// Turns a client-safe API message such as "invalid or expired login code"
    /// into display text: trimmed, with the first letter capitalized.
    static func userFacingMessage(_ serverMessage: String) -> String {
        let trimmed = serverMessage.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let first = trimmed.first else { return "" }
        return first.uppercased() + trimmed.dropFirst()
    }

    /// Whether a GraphQL error message means the request had no valid session.
    static func isSessionError(_ message: String) -> Bool {
        let lowered = message.lowercased()
        return lowered.contains("not authenticated")
            || lowered.contains("authentication required")
            || lowered.contains("unauthorized")
    }

    private static func networkMessage(for error: Error) -> String {
        guard let urlError = error as? URLError else {
            return "Couldn't reach MediaCloset. Check your internet connection and try again."
        }
        switch urlError.code {
        case .notConnectedToInternet, .networkConnectionLost, .dataNotAllowed, .internationalRoamingOff:
            return "You appear to be offline. Check your internet connection and try again."
        case .timedOut:
            return "The MediaCloset server took too long to respond. Please try again."
        case .cancelled:
            return "The request was cancelled."
        default:
            return "Couldn't reach MediaCloset. Check your internet connection and try again."
        }
    }
}

/// Client for the MediaCloset Go GraphQL API
nonisolated final class MediaClosetAPIClient: Sendable {
    static let shared = MediaClosetAPIClient()
    private let secretsManager = SecretsManager.shared

    private init() {}

    /// The MediaCloset API endpoint URL
    var endpointURL: URL? {
        guard let url = secretsManager.mediaClosetAPIEndpoint else {
            Logger.networking.error("No MediaCloset API endpoint available. MEDIACLOSET_API_ENDPOINT must be configured in the xcconfig files.")
            return nil
        }
        return url
    }

    /// Headers for MediaCloset API requests
    private var headers: [String: String] {
        var headers = [
            "Content-Type": "application/json",
            "User-Agent": "MediaCloset-iOS/1.0"
        ]

        // Add API key if available
        if let apiKey = secretsManager.mediaClosetAPIKey {
            headers["X-API-Key"] = apiKey
        } else {
            Logger.networking.error("No MediaCloset API key available, request may fail")
        }

        // Add JWT token if available (for authenticated requests)
        if let token = TokenManager.shared.getToken() {
            headers["Authorization"] = "Bearer \(token)"
        }

        return headers
    }

    // MARK: - GraphQL Response Types

    struct GraphQLResponse<T: Decodable>: Decodable {
        let data: T?
        let errors: [GraphQLResponseError]?
    }

    struct GraphQLResponseError: Decodable {
        let message: String
        let path: [String]?
    }

    // MARK: - Data Models

    /// Movie metadata from the API
    struct MovieData: Decodable {
        let title: String?
        let year: Int?
        let director: String?
        let genre: String?
        let posterUrl: String?
        let plot: String?
        let source: String?

        // Convenience computed property for Swift naming conventions
        var posterURL: String? { posterUrl }
    }

    /// Album metadata from the API
    struct AlbumData: Decodable {
        let artist: String?
        let album: String?
        let year: Int?
        let label: String?
        let genres: [String]?
        let coverUrl: String?
        let source: String?

        // Convenience computed property for Swift naming conventions
        var coverURL: String? { coverUrl }
    }

    // MARK: - Private Methods

    /// Executes a GraphQL query against the MediaCloset API.
    /// `@concurrent` keeps the Keychain read, encoding and decoding off the caller's actor.
    @concurrent private func execute<T: Decodable>(
        operationName: String,
        query: String,
        variables: [String: Any]? = nil
    ) async throws -> T {
        guard let url = endpointURL else {
            throw MediaClosetAPIError.configurationError("MediaCloset API endpoint not configured")
        }

        var request = URLRequest(url: url)
        request.httpMethod = "POST"
        for (key, value) in headers {
            request.addValue(value, forHTTPHeaderField: key)
        }

        let body: [String: Any] = [
            "operationName": operationName,
            "query": query,
            "variables": variables ?? [:]
        ]

        request.httpBody = try JSONSerialization.data(withJSONObject: body)

        Logger.networking.debug("Executing \(operationName, privacy: .public)")
        if let vars = variables {
            Logger.networking.debug("Variables: \(vars, privacy: .private)")
        }

        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await URLSession.shared.data(for: request)
        } catch {
            Logger.networking.error("Network error: \(String(describing: error), privacy: .private)")
            throw MediaClosetAPIError.networkError(error)
        }

        let statusCode = (response as? HTTPURLResponse)?.statusCode
        if let statusCode {
            Logger.networking.debug("HTTP Status: \(statusCode, privacy: .public)")
        }
        Logger.networking.debug("Response: \(String(decoding: data, as: UTF8.self), privacy: .private)")

        return try Self.decodeResult(data: data, statusCode: statusCode)
    }

    /// Maps an API response to its data or a `MediaClosetAPIError`.
    /// GraphQL errors win over the HTTP status, because the API reports
    /// validation errors with a non-2xx status and a GraphQL error body.
    static func decodeResult<T: Decodable>(data: Data, statusCode: Int?) throws -> T {
        if statusCode == 429 {
            Logger.networking.error("Rate limited by the API")
            throw MediaClosetAPIError.rateLimited
        }

        let graphQLResponse: GraphQLResponse<T>
        do {
            graphQLResponse = try JSONDecoder().decode(GraphQLResponse<T>.self, from: data)
        } catch {
            if let statusCode, !(200...299).contains(statusCode) {
                Logger.networking.error("HTTP error \(statusCode, privacy: .public)")
                throw MediaClosetAPIError.httpError(statusCode: statusCode)
            }
            Logger.networking.error("Decoding error: \(String(describing: error), privacy: .private)")
            throw MediaClosetAPIError.parsingError(String(describing: error))
        }

        if let errors = graphQLResponse.errors, !errors.isEmpty {
            let messages = errors.map(\.message)
            Logger.networking.error("GraphQL errors: \(messages.joined(separator: ", "), privacy: .private)")
            throw MediaClosetAPIError.graphQLErrors(messages)
        }

        guard let result = graphQLResponse.data else {
            if let statusCode, !(200...299).contains(statusCode) {
                throw MediaClosetAPIError.httpError(statusCode: statusCode)
            }
            throw MediaClosetAPIError.noData
        }

        return result
    }

    // MARK: - Mutation Response Types

    /// Response from saveMovie mutation
    struct SaveMovieResponse: Decodable {
        let success: Bool
        let movie: SavedMovie?
        let error: String?
    }

    struct SavedMovie: Decodable {
        let id: Int
        let title: String
        let director: String?
        let year: Int?
        let genre: String?
        let coverUrl: String?

        // Convenience computed property for Swift naming conventions
        var coverURL: String? { coverUrl }
    }

    // MARK: - Public API Methods

    /// Saves a movie to the database (auto-fetches poster if not provided)
    /// - Parameters:
    ///   - title: The movie title
    ///   - director: Optional director name
    ///   - year: Optional release year
    ///   - genre: Optional genre
    ///   - coverUrl: Optional cover URL (will be auto-fetched if not provided)
    /// - Returns: SaveMovieResponse with success status and saved movie data
    func saveMovie(title: String, director: String? = nil, year: Int? = nil, genre: String? = nil, coverUrl: String? = nil) async throws -> SaveMovieResponse {
        struct Response: Decodable {
            let saveMovie: SaveMovieResponse
        }

        let query = """
        mutation SaveMovie($input: SaveMovieInput!) {
          saveMovie(input: $input) {
            success
            movie {
              id
              title
              director
              year
              genre
              coverUrl
            }
            error
          }
        }
        """

        var input: [String: Any] = ["title": title]
        if let director = director {
            input["director"] = director
        }
        if let year = year {
            input["year"] = year
        }
        if let genre = genre {
            input["genre"] = genre
        }
        if let coverUrl = coverUrl {
            input["coverUrl"] = coverUrl
        }

        let variables: [String: Any] = ["input": input]

        let response: Response = try await execute(
            operationName: "SaveMovie",
            query: query,
            variables: variables
        )

        return response.saveMovie
    }

    /// Fetches movie metadata by title
    /// - Parameters:
    ///   - title: The movie title
    ///   - director: Optional director name for disambiguation
    ///   - year: Optional release year for disambiguation
    /// - Returns: MovieData if found, nil otherwise
    func fetchMovieByTitle(title: String, director: String? = nil, year: Int? = nil) async throws -> MovieData? {
        struct Response: Decodable {
            let movieByTitle: MovieData?
        }

        let query = """
        query MovieByTitle($title: String!, $director: String, $year: Int) {
          movieByTitle(title: $title, director: $director, year: $year) {
            title
            year
            director
            genre
            posterUrl
            plot
            source
          }
        }
        """

        var variables: [String: Any] = ["title": title]
        if let director = director {
            variables["director"] = director
        }
        if let year = year {
            variables["year"] = year
        }

        let response: Response = try await execute(
            operationName: "MovieByTitle",
            query: query,
            variables: variables
        )

        return response.movieByTitle
    }

    /// Saves an album to the database (auto-fetches cover if not provided)
    /// - Parameters:
    ///   - artist: The artist name
    ///   - album: The album title
    ///   - year: Optional release year
    ///   - label: Optional record label
    ///   - colorVariants: Optional color variants array
    ///   - genres: Optional genres array
    ///   - coverUrl: Optional cover URL (will be auto-fetched if not provided)
    ///   - size: Optional vinyl record size in inches (7, 10, 12, or custom)
    /// - Returns: SaveAlbumResponse with success status and saved album data
    func saveAlbum(artist: String, album: String, year: Int? = nil, label: String? = nil, colorVariants: [String]? = nil, genres: [String]? = nil, coverUrl: String? = nil, size: Int? = nil) async throws -> SaveAlbumResponse {
        struct Response: Decodable {
            let saveAlbum: SaveAlbumResponse
        }

        let query = """
        mutation SaveAlbum($input: SaveAlbumInput!) {
          saveAlbum(input: $input) {
            success
            album {
              id
              artist
              album
              year
              label
              color_variants
              genres
              coverUrl
              size
            }
            error
          }
        }
        """

        var input: [String: Any] = [
            "artist": artist,
            "album": album
        ]
        if let year = year {
            input["year"] = year
        }
        if let label = label {
            input["label"] = label
        }
        if let colorVariants = colorVariants, !colorVariants.isEmpty {
            input["color_variants"] = colorVariants
        }
        if let genres = genres, !genres.isEmpty {
            input["genres"] = genres
        }
        if let coverUrl = coverUrl {
            input["coverUrl"] = coverUrl
        }
        if let size = size {
            input["size"] = size
        }

        let variables: [String: Any] = ["input": input]

        let response: Response = try await execute(
            operationName: "SaveAlbum",
            query: query,
            variables: variables
        )

        return response.saveAlbum
    }

    /// Response from saveAlbum mutation
    struct SaveAlbumResponse: Decodable {
        let success: Bool
        let album: SavedAlbum?
        let error: String?
    }

    struct SavedAlbum: Decodable {
        let id: Int
        let artist: String
        let album: String
        let year: Int?
        let label: String?
        let color_variants: [String]?
        let genres: [String]?
        let coverUrl: String?
        let size: Int?

        // Convenience computed property for Swift naming conventions
        var coverURL: String? { coverUrl }
        var colorVariants: [String]? { color_variants }
    }

    /// Fetches album metadata by artist and title
    /// - Parameters:
    ///   - artist: The artist name
    ///   - album: The album title
    /// - Returns: AlbumData if found, nil otherwise
    func fetchAlbumByArtistAndTitle(artist: String, album: String) async throws -> AlbumData? {
        struct Response: Decodable {
            let albumByArtistAndTitle: AlbumData?
        }

        let query = """
        query AlbumByArtistAndTitle($artist: String!, $album: String!) {
          albumByArtistAndTitle(artist: $artist, album: $album) {
            artist
            album
            year
            label
            genres
            coverUrl
            source
          }
        }
        """

        let variables: [String: Any] = [
            "artist": artist,
            "album": album
        ]

        let response: Response = try await execute(
            operationName: "AlbumByArtistAndTitle",
            query: query,
            variables: variables
        )

        return response.albumByArtistAndTitle
    }

    /// Fetches album metadata by barcode (UPC)
    /// - Parameter barcode: The barcode/UPC
    /// - Returns: AlbumData if found, nil otherwise
    func fetchAlbumByBarcode(barcode: String) async throws -> AlbumData? {
        struct Response: Decodable {
            let albumByBarcode: AlbumData?
        }

        let query = """
        query AlbumByBarcode($barcode: String!) {
          albumByBarcode(barcode: $barcode) {
            artist
            album
            year
            label
            genres
            coverUrl
            source
          }
        }
        """

        let variables: [String: Any] = ["barcode": barcode]

        let response: Response = try await execute(
            operationName: "AlbumByBarcode",
            query: query,
            variables: variables
        )

        return response.albumByBarcode
    }

    /// Fetches movie metadata by barcode (UPC)
    /// - Parameter barcode: The barcode/UPC
    /// - Returns: MovieData if found, nil otherwise
    /// - Note: This is currently not implemented on the backend
    func fetchMovieByBarcode(barcode: String) async throws -> MovieData? {
        struct Response: Decodable {
            let movieByBarcode: MovieData?
        }

        let query = """
        query MovieByBarcode($barcode: String!) {
          movieByBarcode(barcode: $barcode) {
            title
            year
            director
            genre
            posterUrl
            plot
            source
          }
        }
        """

        let variables: [String: Any] = ["barcode": barcode]

        let response: Response = try await execute(
            operationName: "MovieByBarcode",
            query: query,
            variables: variables
        )

        return response.movieByBarcode
    }

    // MARK: - List Queries

    /// Movie record from database
    struct Movie: Decodable {
        let id: String
        let title: String
        let director: String?
        let year: Int?
        let genre: String?
        let coverUrl: String?
        let createdAt: String?
        let updatedAt: String?

        var coverURL: String? { coverUrl }
    }

    /// Album record from database
    struct Album: Decodable {
        let id: String
        let artist: String
        let album: String
        let year: Int?
        let label: String?
        let color_variants: [String]?
        let genres: [String]?
        let coverUrl: String?
        let size: Int?
        let createdAt: String?
        let updatedAt: String?

        var coverURL: String? { coverUrl }
        var colorVariants: [String]? { color_variants }
    }

    /// Fetches movies for the current user's collection
    /// - Returns: Array of Movie records owned by the current user
    func fetchMovies() async throws -> [Movie] {
        guard let userId = TokenManager.shared.getUserId() else {
            throw MediaClosetAPIError.notAuthenticated
        }

        struct Response: Decodable {
            let userMovies: [Movie]
        }

        let query = """
        query GetUserMovies($userId: String!) {
          userMovies(userId: $userId) {
            id
            title
            director
            year
            genre
            coverUrl
            createdAt
            updatedAt
          }
        }
        """

        let variables: [String: Any] = ["userId": userId]

        let response: Response = try await execute(
            operationName: "GetUserMovies",
            query: query,
            variables: variables
        )

        return response.userMovies
    }

    /// Fetches albums for the current user's collection
    /// - Returns: Array of Album records owned by the current user
    func fetchAlbums() async throws -> [Album] {
        guard let userId = TokenManager.shared.getUserId() else {
            throw MediaClosetAPIError.notAuthenticated
        }

        struct Response: Decodable {
            let userAlbums: [Album]
        }

        let query = """
        query GetUserAlbums($userId: String!) {
          userAlbums(userId: $userId) {
            id
            artist
            album
            year
            label
            color_variants
            genres
            coverUrl
            size
            createdAt
            updatedAt
          }
        }
        """

        let variables: [String: Any] = ["userId": userId]

        let response: Response = try await execute(
            operationName: "GetUserAlbums",
            query: query,
            variables: variables
        )

        return response.userAlbums
    }

    /// Fetches a single movie by ID
    /// - Parameter id: The movie ID
    /// - Returns: Movie if found, nil otherwise
    func fetchMovie(id: String) async throws -> Movie? {
        struct Response: Decodable {
            let movie: Movie?
        }

        let query = """
        query GetMovie($id: String!) {
          movie(id: $id) {
            id
            title
            director
            year
            genre
            coverUrl
            createdAt
            updatedAt
          }
        }
        """

        let variables: [String: Any] = ["id": id]

        let response: Response = try await execute(
            operationName: "GetMovie",
            query: query,
            variables: variables
        )

        return response.movie
    }

    /// Fetches a single album by ID
    /// - Parameter id: The album ID
    /// - Returns: Album if found, nil otherwise
    func fetchAlbum(id: String) async throws -> Album? {
        struct Response: Decodable {
            let album: Album?
        }

        let query = """
        query GetAlbum($id: String!) {
          album(id: $id) {
            id
            artist
            album
            year
            label
            color_variants
            genres
            coverUrl
            size
            createdAt
            updatedAt
          }
        }
        """

        let variables: [String: Any] = ["id": id]

        let response: Response = try await execute(
            operationName: "GetAlbum",
            query: query,
            variables: variables
        )

        return response.album
    }

    /// Updates an existing movie
    /// - Parameters:
    ///   - id: The movie ID
    ///   - title: Optional new title
    ///   - director: Optional new director
    ///   - year: Optional new year
    ///   - genre: Optional new genre
    ///   - coverUrl: Optional new cover URL
    /// - Returns: UpdateMovieResponse with success status and updated movie data
    func updateMovie(id: String, title: String? = nil, director: String? = nil, year: Int? = nil, genre: String? = nil, coverUrl: String? = nil) async throws -> UpdateMovieResponse {
        struct Response: Decodable {
            let updateMovie: UpdateMovieResponse
        }

        let query = """
        mutation UpdateMovie($id: String!, $input: UpdateMovieInput!) {
          updateMovie(id: $id, input: $input) {
            success
            movie {
              id
              title
              director
              year
              genre
              coverUrl
              createdAt
              updatedAt
            }
            error
          }
        }
        """

        var input: [String: Any] = [:]
        if let title = title {
            input["title"] = title
        }
        if let director = director {
            input["director"] = director
        }
        if let year = year {
            input["year"] = year
        }
        if let genre = genre {
            input["genre"] = genre
        }
        if let coverUrl = coverUrl {
            input["coverUrl"] = coverUrl
        }

        let variables: [String: Any] = [
            "id": id,
            "input": input
        ]

        let response: Response = try await execute(
            operationName: "UpdateMovie",
            query: query,
            variables: variables
        )

        return response.updateMovie
    }

    /// Response from updateMovie mutation
    struct UpdateMovieResponse: Decodable {
        let success: Bool
        let movie: Movie?
        let error: String?
    }

    /// Updates an existing album
    /// - Parameters:
    ///   - id: The album ID
    ///   - artist: Optional new artist
    ///   - album: Optional new album title
    ///   - year: Optional new year
    ///   - label: Optional new label
    ///   - colorVariants: Optional new color variants array
    ///   - genres: Optional new genres array
    ///   - coverUrl: Optional new cover URL
    ///   - size: Optional vinyl record size in inches (7, 10, 12, or custom)
    /// - Returns: UpdateAlbumResponse with success status and updated album data
    func updateAlbum(id: String, artist: String? = nil, album: String? = nil, year: Int? = nil, label: String? = nil, colorVariants: [String]? = nil, genres: [String]? = nil, coverUrl: String? = nil, size: Int? = nil) async throws -> UpdateAlbumResponse {
        struct Response: Decodable {
            let updateAlbum: UpdateAlbumResponse
        }

        let query = """
        mutation UpdateAlbum($id: String!, $input: UpdateAlbumInput!) {
          updateAlbum(id: $id, input: $input) {
            success
            album {
              id
              artist
              album
              year
              label
              color_variants
              genres
              coverUrl
              size
              createdAt
              updatedAt
            }
            error
          }
        }
        """

        var input: [String: Any] = [:]
        if let artist = artist {
            input["artist"] = artist
        }
        if let album = album {
            input["album"] = album
        }
        if let year = year {
            input["year"] = year
        }
        if let label = label {
            input["label"] = label
        }
        if let colorVariants = colorVariants, !colorVariants.isEmpty {
            input["color_variants"] = colorVariants
        }
        if let genres = genres, !genres.isEmpty {
            input["genres"] = genres
        }
        if let coverUrl = coverUrl {
            input["coverUrl"] = coverUrl
        }
        if let size = size {
            input["size"] = size
        }

        let variables: [String: Any] = [
            "id": id,
            "input": input
        ]

        let response: Response = try await execute(
            operationName: "UpdateAlbum",
            query: query,
            variables: variables
        )

        return response.updateAlbum
    }

    /// Response from updateAlbum mutation
    struct UpdateAlbumResponse: Decodable {
        let success: Bool
        let album: Album?
        let error: String?
    }

    /// Deletes a movie by ID
    /// - Parameter id: The movie ID
    /// - Returns: DeleteResponse with success status
    func deleteMovie(id: String) async throws -> DeleteResponse {
        struct Response: Decodable {
            let deleteMovie: DeleteResponse
        }

        let query = """
        mutation DeleteMovie($id: String!) {
          deleteMovie(id: $id) {
            success
            error
          }
        }
        """

        let variables: [String: Any] = ["id": id]

        let response: Response = try await execute(
            operationName: "DeleteMovie",
            query: query,
            variables: variables
        )

        return response.deleteMovie
    }

    /// Deletes an album by ID
    /// - Parameter id: The album ID
    /// - Returns: DeleteResponse with success status
    func deleteAlbum(id: String) async throws -> DeleteResponse {
        struct Response: Decodable {
            let deleteAlbum: DeleteResponse
        }

        let query = """
        mutation DeleteAlbum($id: String!) {
          deleteAlbum(id: $id) {
            success
            error
          }
        }
        """

        let variables: [String: Any] = ["id": id]

        let response: Response = try await execute(
            operationName: "DeleteAlbum",
            query: query,
            variables: variables
        )

        return response.deleteAlbum
    }

    /// Response from delete mutations
    struct DeleteResponse: Decodable {
        let success: Bool
        let error: String?
    }

    /// Checks if the API is healthy and reachable
    /// - Returns: true if the API is healthy, false otherwise
    func checkHealth() async -> Bool {
        struct HealthResponse: Decodable {
            let health: Health
        }

        struct Health: Decodable {
            let status: String
            let version: String
            let uptime: Int
        }

        let query = """
        query Health {
          health {
            status
            version
            uptime
          }
        }
        """

        do {
            let response: HealthResponse = try await execute(
                operationName: "Health",
                query: query
            )

            Logger.networking.debug("Health check: \(response.health.status, privacy: .public)")
            Logger.networking.debug("Server version: \(response.health.version, privacy: .public)")
            Logger.networking.debug("Server uptime: \(response.health.uptime, privacy: .public)s")

            return response.health.status == "ok"
        } catch {
            Logger.networking.error("Health check failed: \(String(describing: error), privacy: .private)")
            return false
        }
    }

    // MARK: - Authentication

    /// Response from requestLoginCode mutation
    struct RequestLoginCodeResponse: Decodable {
        let success: Bool
        let message: String?
        let error: String?
    }

    /// Response from verifyLoginCode mutation
    struct VerifyLoginCodeResponse: Decodable {
        let success: Bool
        let token: String?
        let user: AuthUser?
        let error: String?
    }

    /// Requests a login code to be sent to the user's email
    /// - Parameter email: The user's email address
    /// - Returns: RequestLoginCodeResponse with success status and message
    func requestLoginCode(email: String) async throws -> RequestLoginCodeResponse {
        struct Response: Decodable {
            let requestLoginCode: RequestLoginCodeResponse
        }

        let query = """
        mutation RequestLoginCode($email: String!) {
          requestLoginCode(email: $email) {
            success
            message
            error
          }
        }
        """

        let variables: [String: Any] = ["email": email]

        let response: Response = try await execute(
            operationName: "RequestLoginCode",
            query: query,
            variables: variables
        )

        return response.requestLoginCode
    }

    /// Verifies the login code and returns a JWT token
    /// - Parameters:
    ///   - email: The user's email address
    ///   - code: The 6-digit verification code
    /// - Returns: VerifyLoginCodeResponse with token and user info
    func verifyLoginCode(email: String, code: String) async throws -> VerifyLoginCodeResponse {
        struct Response: Decodable {
            let verifyLoginCode: VerifyLoginCodeResponse
        }

        let query = """
        mutation VerifyLoginCode($email: String!, $code: String!) {
          verifyLoginCode(email: $email, code: $code) {
            success
            token
            user {
              id
              email
              createdAt
              updatedAt
            }
            error
          }
        }
        """

        let variables: [String: Any] = [
            "email": email,
            "code": code
        ]

        let response: Response = try await execute(
            operationName: "VerifyLoginCode",
            query: query,
            variables: variables
        )

        return response.verifyLoginCode
    }

    /// Fetches the current authenticated user
    /// - Returns: AuthUser if authenticated, nil otherwise
    func fetchCurrentUser() async throws -> AuthUser? {
        struct Response: Decodable {
            let me: AuthUser?
        }

        let query = """
        query Me {
          me {
            id
            email
            createdAt
            updatedAt
          }
        }
        """

        let response: Response = try await execute(
            operationName: "Me",
            query: query
        )

        return response.me
    }

    // MARK: - Paginated List Queries

    /// Fetches movies for the current user with pagination, sorting, and search
    /// - Parameters:
    ///   - limit: Number of items per page (default: 25)
    ///   - offset: Number of items to skip (default: 0)
    ///   - sortField: Field to sort by (default: .createdAt)
    ///   - sortOrder: Sort direction (default: .desc)
    ///   - search: Optional search term to filter results
    /// - Returns: MovieConnection with items and page info
    func fetchMoviesPaginated(
        limit: Int = 25,
        offset: Int = 0,
        sortField: SortField = .createdAt,
        sortOrder: SortOrder = .desc,
        search: String? = nil
    ) async throws -> MovieConnection {
        guard let userId = TokenManager.shared.getUserId() else {
            throw MediaClosetAPIError.notAuthenticated
        }

        struct Response: Decodable {
            let userMoviesPaginated: MovieConnection
        }

        let query = """
        query GetUserMoviesPaginated($userId: String!, $pagination: PaginationInput, $sort: SortInput, $search: String) {
          userMoviesPaginated(userId: $userId, pagination: $pagination, sort: $sort, search: $search) {
            items {
              id
              title
              director
              year
              genre
              coverUrl
              createdAt
              updatedAt
            }
            pageInfo {
              hasNextPage
              totalCount
            }
          }
        }
        """

        var variables: [String: Any] = [
            "userId": userId,
            "pagination": [
                "limit": limit,
                "offset": offset
            ],
            "sort": [
                "field": sortField.rawValue,
                "order": sortOrder.rawValue
            ]
        ]

        if let search = search, !search.isEmpty {
            variables["search"] = search
        }

        let response: Response = try await execute(
            operationName: "GetUserMoviesPaginated",
            query: query,
            variables: variables
        )

        return response.userMoviesPaginated
    }

    // MARK: - Cassette Methods

    /// Cassette record from database
    struct Cassette: Decodable {
        let id: String
        let artist: String
        let album: String
        let year: Int?
        let label: String?
        let genres: [String]?
        let coverUrl: String?
        let tapeType: String?
        let createdAt: String?
        let updatedAt: String?

        var coverURL: String? { coverUrl }
    }

    /// Response from saveCassette mutation
    struct SaveCassetteResponse: Decodable {
        let success: Bool
        let cassette: SavedCassette?
        let error: String?
    }

    struct SavedCassette: Decodable {
        let id: Int
        let artist: String
        let album: String
        let year: Int?
        let label: String?
        let genres: [String]?
        let coverUrl: String?
        let tapeType: String?

        var coverURL: String? { coverUrl }
    }

    /// Response from updateCassette mutation
    struct UpdateCassetteResponse: Decodable {
        let success: Bool
        let cassette: Cassette?
        let error: String?
    }

    /// Saves a cassette to the database (auto-fetches cover if not provided)
    func saveCassette(artist: String, album: String, year: Int? = nil, label: String? = nil, genres: [String]? = nil, coverUrl: String? = nil, tapeType: String? = nil) async throws -> SaveCassetteResponse {
        struct Response: Decodable {
            let saveCassette: SaveCassetteResponse
        }

        let query = """
        mutation SaveCassette($input: SaveCassetteInput!) {
          saveCassette(input: $input) {
            success
            cassette {
              id
              artist
              album
              year
              label
              genres
              coverUrl
              tapeType
            }
            error
          }
        }
        """

        var input: [String: Any] = [
            "artist": artist,
            "album": album
        ]
        if let year = year {
            input["year"] = year
        }
        if let label = label {
            input["label"] = label
        }
        if let genres = genres, !genres.isEmpty {
            input["genres"] = genres
        }
        if let coverUrl = coverUrl {
            input["coverUrl"] = coverUrl
        }
        if let tapeType = tapeType {
            input["tapeType"] = tapeType
        }

        let variables: [String: Any] = ["input": input]

        let response: Response = try await execute(
            operationName: "SaveCassette",
            query: query,
            variables: variables
        )

        return response.saveCassette
    }

    /// Updates an existing cassette
    func updateCassette(id: String, artist: String? = nil, album: String? = nil, year: Int? = nil, label: String? = nil, genres: [String]? = nil, coverUrl: String? = nil, tapeType: String? = nil) async throws -> UpdateCassetteResponse {
        struct Response: Decodable {
            let updateCassette: UpdateCassetteResponse
        }

        let query = """
        mutation UpdateCassette($id: String!, $input: UpdateCassetteInput!) {
          updateCassette(id: $id, input: $input) {
            success
            cassette {
              id
              artist
              album
              year
              label
              genres
              coverUrl
              tapeType
              createdAt
              updatedAt
            }
            error
          }
        }
        """

        var input: [String: Any] = [:]
        if let artist = artist {
            input["artist"] = artist
        }
        if let album = album {
            input["album"] = album
        }
        if let year = year {
            input["year"] = year
        }
        if let label = label {
            input["label"] = label
        }
        if let genres = genres, !genres.isEmpty {
            input["genres"] = genres
        }
        if let coverUrl = coverUrl {
            input["coverUrl"] = coverUrl
        }
        if let tapeType = tapeType {
            input["tapeType"] = tapeType
        }

        let variables: [String: Any] = [
            "id": id,
            "input": input
        ]

        let response: Response = try await execute(
            operationName: "UpdateCassette",
            query: query,
            variables: variables
        )

        return response.updateCassette
    }

    /// Deletes a cassette by ID
    func deleteCassette(id: String) async throws -> DeleteResponse {
        struct Response: Decodable {
            let deleteCassette: DeleteResponse
        }

        let query = """
        mutation DeleteCassette($id: String!) {
          deleteCassette(id: $id) {
            success
            error
          }
        }
        """

        let variables: [String: Any] = ["id": id]

        let response: Response = try await execute(
            operationName: "DeleteCassette",
            query: query,
            variables: variables
        )

        return response.deleteCassette
    }

    /// Fetches a single cassette by ID
    func fetchCassette(id: String) async throws -> Cassette? {
        struct Response: Decodable {
            let cassette: Cassette?
        }

        let query = """
        query GetCassette($id: String!) {
          cassette(id: $id) {
            id
            artist
            album
            year
            label
            genres
            coverUrl
            tapeType
            createdAt
            updatedAt
          }
        }
        """

        let variables: [String: Any] = ["id": id]

        let response: Response = try await execute(
            operationName: "GetCassette",
            query: query,
            variables: variables
        )

        return response.cassette
    }

    /// Fetches cassettes for the current user with pagination, sorting, and search
    func fetchCassettesPaginated(
        limit: Int = 25,
        offset: Int = 0,
        sortField: SortField = .createdAt,
        sortOrder: SortOrder = .desc,
        search: String? = nil
    ) async throws -> CassetteConnection {
        guard let userId = TokenManager.shared.getUserId() else {
            throw MediaClosetAPIError.notAuthenticated
        }

        struct Response: Decodable {
            let userCassettesPaginated: CassetteConnection
        }

        let query = """
        query GetUserCassettesPaginated($userId: String!, $pagination: PaginationInput, $sort: SortInput, $search: String) {
          userCassettesPaginated(userId: $userId, pagination: $pagination, sort: $sort, search: $search) {
            items {
              id
              artist
              album
              year
              label
              genres
              coverUrl
              tapeType
              createdAt
              updatedAt
            }
            pageInfo {
              hasNextPage
              totalCount
            }
          }
        }
        """

        var variables: [String: Any] = [
            "userId": userId,
            "pagination": [
                "limit": limit,
                "offset": offset
            ],
            "sort": [
                "field": sortField.rawValue,
                "order": sortOrder.rawValue
            ]
        ]

        if let search = search, !search.isEmpty {
            variables["search"] = search
        }

        let response: Response = try await execute(
            operationName: "GetUserCassettesPaginated",
            query: query,
            variables: variables
        )

        return response.userCassettesPaginated
    }

    /// Fetches cassette/album metadata by barcode (UPC) - reuses album barcode lookup
    func fetchCassetteByBarcode(barcode: String) async throws -> AlbumData? {
        struct Response: Decodable {
            let cassetteByBarcode: AlbumData?
        }

        let query = """
        query CassetteByBarcode($barcode: String!) {
          cassetteByBarcode(barcode: $barcode) {
            artist
            album
            year
            label
            genres
            coverUrl
            source
          }
        }
        """

        let variables: [String: Any] = ["barcode": barcode]

        let response: Response = try await execute(
            operationName: "CassetteByBarcode",
            query: query,
            variables: variables
        )

        return response.cassetteByBarcode
    }

    // MARK: - Image Upload

    /// Response from requestImageUploadURL mutation
    struct ImageUploadURLResponse: Decodable {
        let uploadUrl: String
        let imageUrl: String
    }

    /// Requests a presigned S3 URL for uploading a cover image
    /// - Parameter contentType: The MIME type of the image (e.g. "image/jpeg")
    /// - Returns: ImageUploadURLResponse with the presigned upload URL and final public image URL
    func requestImageUploadURL(contentType: String) async throws -> ImageUploadURLResponse {
        struct Response: Decodable {
            let requestImageUploadURL: ImageUploadURLResponse
        }

        let query = """
        mutation RequestImageUploadURL($contentType: String!) {
          requestImageUploadURL(contentType: $contentType) {
            uploadUrl
            imageUrl
          }
        }
        """

        let variables: [String: Any] = ["contentType": contentType]

        let response: Response = try await execute(
            operationName: "RequestImageUploadURL",
            query: query,
            variables: variables
        )

        return response.requestImageUploadURL
    }

    // MARK: - App Version Config

    /// Response type for app version configuration
    struct AppVersionConfig: Decodable {
        let minimumIOSVersion: String
        let updateMessage: String
        let forceUpdate: Bool
        let storeURL: String
    }

    /// Fetches the app version configuration for forced update checks
    /// - Returns: AppVersionConfig with minimum version requirements
    func fetchAppVersionConfig() async throws -> AppVersionConfig {
        struct Response: Decodable {
            let appVersionConfig: AppVersionConfig
        }

        let query = """
        query AppVersionConfig {
          appVersionConfig {
            minimumIOSVersion
            updateMessage
            forceUpdate
            storeURL
          }
        }
        """

        let response: Response = try await execute(
            operationName: "AppVersionConfig",
            query: query
        )

        return response.appVersionConfig
    }

    /// Fetches albums for the current user with pagination, sorting, and search
    /// - Parameters:
    ///   - limit: Number of items per page (default: 25)
    ///   - offset: Number of items to skip (default: 0)
    ///   - sortField: Field to sort by (default: .createdAt)
    ///   - sortOrder: Sort direction (default: .desc)
    ///   - search: Optional search term to filter results
    /// - Returns: AlbumConnection with items and page info
    func fetchAlbumsPaginated(
        limit: Int = 25,
        offset: Int = 0,
        sortField: SortField = .createdAt,
        sortOrder: SortOrder = .desc,
        search: String? = nil
    ) async throws -> AlbumConnection {
        guard let userId = TokenManager.shared.getUserId() else {
            throw MediaClosetAPIError.notAuthenticated
        }

        struct Response: Decodable {
            let userAlbumsPaginated: AlbumConnection
        }

        let query = """
        query GetUserAlbumsPaginated($userId: String!, $pagination: PaginationInput, $sort: SortInput, $search: String) {
          userAlbumsPaginated(userId: $userId, pagination: $pagination, sort: $sort, search: $search) {
            items {
              id
              artist
              album
              year
              label
              color_variants
              genres
              coverUrl
              size
              createdAt
              updatedAt
            }
            pageInfo {
              hasNextPage
              totalCount
            }
          }
        }
        """

        var variables: [String: Any] = [
            "userId": userId,
            "pagination": [
                "limit": limit,
                "offset": offset
            ],
            "sort": [
                "field": sortField.rawValue,
                "order": sortOrder.rawValue
            ]
        ]

        if let search = search, !search.isEmpty {
            variables["search"] = search
        }

        let response: Response = try await execute(
            operationName: "GetUserAlbumsPaginated",
            query: query,
            variables: variables
        )

        return response.userAlbumsPaginated
    }
}
