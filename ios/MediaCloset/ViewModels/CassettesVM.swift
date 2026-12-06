//
//  ViewModels/CassettesVM.swift
//  MediaCloset
//
import Foundation
import os
import UIKit
import Combine

@MainActor
final class CassettesVM: ObservableObject {
    // MARK: - Published Properties
    @Published var items: [CassetteListItem] = []
    @Published var search = ""
    @Published var isLoading = false
    @Published var isLoadingMore = false
    @Published var errorMessage: String? = nil
    @Published var sortField: SortField = .createdAt
    @Published var sortOrder: SortOrder = .desc

    // MARK: - Pagination State
    private var hasNextPage = true
    private var totalCount = 0
    private var currentOffset = 0
    private let pageSize = 25
    private var hasLoadedOnce = false

    // MARK: - Debounce
    private var searchDebounceTask: Task<Void, Never>?
    private let debounceDelay: UInt64 = 300_000_000
    private let skeletonMinDuration: UInt64 = 800_000_000

    init() {
        NotificationCenter.default.addObserver(
            forName: UIApplication.didBecomeActiveNotification,
            object: nil,
            queue: .main
        ) { [weak self] _ in
            Task {
                await self?.retryLoadWithSecretRefresh()
            }
        }
    }

    deinit {
        NotificationCenter.default.removeObserver(self)
        searchDebounceTask?.cancel()
    }

    // MARK: - Public Methods

    func load() async {
        if hasLoadedOnce {
            await refresh()
            return
        }
        hasLoadedOnce = true
        await loadInitial()
    }

    func loadInitial() async {
        isLoading = true
        errorMessage = nil

        currentOffset = 0
        hasNextPage = true
        items = []

        defer { isLoading = false }

        async let fetch: () = fetchFirstPage()
        async let minDelay: () = Task.sleep(nanoseconds: skeletonMinDuration)
        _ = await (fetch, try? minDelay)
    }

    func refresh() async {
        guard !isLoading else { return }
        errorMessage = nil
        currentOffset = 0
        hasNextPage = true

        await fetchFirstPage()
    }

    private func fetchFirstPage() async {
        do {
            let searchTerm = search.isEmpty ? nil : search
            let connection = try await MediaClosetAPIClient.shared.fetchCassettesPaginated(
                limit: pageSize,
                offset: 0,
                sortField: sortField,
                sortOrder: sortOrder,
                search: searchTerm
            )

            items = connection.items.map { cassette in
                CassetteListItem(
                    id: cassette.id,
                    artist: cassette.artist,
                    album: cassette.album,
                    year: cassette.year,
                    genres: cassette.genres ?? [],
                    coverUrl: cassette.coverUrl,
                    tapeType: cassette.tapeType
                )
            }

            hasNextPage = connection.pageInfo.hasNextPage
            totalCount = connection.pageInfo.totalCount
            currentOffset = items.count

            Logger.networking.debug("Loaded \(self.items.count, privacy: .public) of \(self.totalCount, privacy: .public) cassettes, hasNextPage: \(self.hasNextPage, privacy: .public)")
        } catch {
            Logger.networking.error("Cassettes fetch error: \(String(describing: error), privacy: .private)")
            errorMessage = "Failed to load cassettes: \(error.localizedDescription)"
        }
    }

    func loadMore() async {
        guard !isLoadingMore && !isLoading && hasNextPage else { return }

        isLoadingMore = true
        defer { isLoadingMore = false }

        do {
            let searchTerm = search.isEmpty ? nil : search
            let connection = try await MediaClosetAPIClient.shared.fetchCassettesPaginated(
                limit: pageSize,
                offset: currentOffset,
                sortField: sortField,
                sortOrder: sortOrder,
                search: searchTerm
            )

            let newItems = connection.items.map { cassette in
                CassetteListItem(
                    id: cassette.id,
                    artist: cassette.artist,
                    album: cassette.album,
                    year: cassette.year,
                    genres: cassette.genres ?? [],
                    coverUrl: cassette.coverUrl,
                    tapeType: cassette.tapeType
                )
            }

            items.append(contentsOf: newItems)
            hasNextPage = connection.pageInfo.hasNextPage
            currentOffset = items.count

            Logger.networking.debug("Loaded more: now \(self.items.count, privacy: .public) of \(self.totalCount, privacy: .public) cassettes, hasNextPage: \(self.hasNextPage, privacy: .public)")
        } catch {
            Logger.networking.error("Load more error: \(String(describing: error), privacy: .private)")
        }
    }

    func searchChanged() {
        searchDebounceTask?.cancel()
        searchDebounceTask = Task {
            do {
                try await Task.sleep(nanoseconds: debounceDelay)
                await loadInitial()
            } catch {
                // Task was cancelled
            }
        }
    }

    func sortChanged() {
        Task {
            await loadInitial()
        }
    }

    func shouldLoadMore(currentItem: CassetteListItem) -> Bool {
        guard let index = items.firstIndex(where: { $0.id == currentItem.id }) else {
            return false
        }
        return index >= items.count - 5 && hasNextPage && !isLoadingMore && !isLoading
    }

    func delete(id: String) async {
        do {
            let response = try await MediaClosetAPIClient.shared.deleteCassette(id: id)
            if response.success {
                items.removeAll { $0.id == id }
                totalCount -= 1
                currentOffset = items.count
                Logger.networking.info("Deleted cassette \(id, privacy: .private)")
            } else {
                let errorMsg = response.error ?? "Unknown error"
                Logger.networking.error("Failed to delete cassette: \(errorMsg, privacy: .private)")
            }
        } catch {
            Logger.networking.error("Delete cassette error: \(String(describing: error), privacy: .private)")
        }
    }

    // MARK: - Private Methods

    private func retryLoadWithSecretRefresh() async {
        let secretsAvailable = SecretsManager.shared.isConfigured

        if !secretsAvailable {
            Logger.secrets.error("Secrets still not available after refresh attempt")
        } else {
            Logger.secrets.info("Secrets are now available, retrying load")
        }

        await load()
    }
}
