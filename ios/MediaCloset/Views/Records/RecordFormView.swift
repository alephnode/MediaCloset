//
//  Views/Records/RecordFormView.swift
//  MediaCloset
//
//  Created by Stephen Ward on 10/11/25.
//
import SwiftUI
import os

struct RecordFormView: View {
    @Environment(\.dismiss) private var dismiss
    @State private var artist = ""
    @State private var album = ""
    @State private var year: Int? = nil
    @State private var selectedSizeOption: VinylSizeOption = .twelve
    @State private var customSizeText = ""
    @State private var colorVariantsArray: [String] = []
    @State private var genres = ""
    @State private var tracks: [TrackRow] = []
    @State private var isSaving = false
    @State private var savingStatus = ""
    @State private var showingBarcodeScanner = false
    @State private var isFetchingBarcodeData = false
    @State private var barcodeErrorMessage: String? = nil
    @State private var showBarcodeResult = false
    @State private var errorAlert: String? = nil
    @State private var showingErrorAlert = false
    @State private var selectedCoverImage: UIImage? = nil

    var onSaved: () -> Void

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Button {
                        showingBarcodeScanner = true
                    } label: {
                        Label("Scan Barcode", systemImage: "barcode.viewfinder")
                            .font(.body.weight(.medium))
                            .frame(maxWidth: .infinity)
                    }
                    .buttonStyle(.borderedProminent)
                    .controlSize(.large)

                    if isFetchingBarcodeData {
                        HStack(spacing: 8) {
                            ProgressView()
                                .controlSize(.small)
                            Text("Looking up album information...")
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                        }
                    }

                    if let errorMessage = barcodeErrorMessage {
                        HStack(spacing: 8) {
                            Image(systemName: "exclamationmark.triangle.fill")
                                .foregroundColor(.orange)
                            Text(errorMessage)
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                        }
                    }

                    if showBarcodeResult && !artist.isEmpty {
                        HStack(spacing: 8) {
                            Image(systemName: "checkmark.circle.fill")
                                .foregroundColor(.green)
                            Text("Album information found and populated")
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                        }
                    }
                }

                Section("Main") {
                    TextField("Artist", text: $artist)
                    TextField("Album", text: $album)
                    TextField("Year", value: $year, formatter: NumberFormatter())
                        .keyboardType(.numberPad)
                    ColorVariantTagEditor(variants: $colorVariantsArray)
                    TextField("Genres (comma-separated)", text: $genres)
                }

                Section("Vinyl Size") {
                    Picker("Size", selection: $selectedSizeOption) {
                        ForEach(VinylSizeOption.allCases) { option in
                            Text(option.displayName).tag(option)
                        }
                    }
                    .pickerStyle(.segmented)

                    if selectedSizeOption == .other {
                        TextField("Size (inches)", text: $customSizeText)
                            .keyboardType(.numberPad)
                    }
                }

                Section("Cover Image") {
                    CoverImagePicker(existingURL: nil, selectedImage: $selectedCoverImage)
                }

                Section("Tracks") {
                    ForEach($tracks) { $row in
                        HStack {
                            TextField("#", value: $row.trackNo, formatter: NumberFormatter())
                                .frame(width: 40)
                                .keyboardType(.numberPad)
                            TextField("Title", text: $row.title)
                            TextField("Duration", value: $row.durationSec, formatter: NumberFormatter())
                                .frame(width: 80)
                                .keyboardType(.numberPad)
                        }
                    }
                    Button {
                        tracks.append(TrackRow())
                    } label: {
                        Label("Add Track", systemImage: "plus.circle.fill")
                    }
                }
            }
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if isSaving {
                        ProgressView()
                    } else {
                        Button("Save") {
                            Task { await save() }
                        }
                        .fontWeight(.semibold)
                        .disabled(artist.isEmpty || album.isEmpty)
                    }
                }
            }
            .navigationTitle("New Record")
            .alert("Error", isPresented: $showingErrorAlert) {
                Button("OK", role: .cancel) { }
            } message: {
                Text(errorAlert ?? "An unknown error occurred")
            }
            .sheet(isPresented: $showingBarcodeScanner) {
                BarcodeScannerView { barcode in
                    Task {
                        await handleBarcodeScanned(barcode)
                    }
                }
            }
        }
        .overlay {
            if isSaving {
                ZStack {
                    Color.black.opacity(0.2)
                        .ignoresSafeArea()
                    VStack(spacing: 16) {
                        ProgressView()
                            .controlSize(.large)
                        Text("Saving album...")
                            .font(.headline)
                        if !savingStatus.isEmpty {
                            Text(savingStatus)
                                .font(.subheadline)
                                .foregroundStyle(.secondary)
                        }
                    }
                    .padding(28)
                    .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 16))
                }
            }
        }
        .interactiveDismissDisabled(isSaving)
    }

    func save() async {
        isSaving = true

        do {
            // Upload cover image if the user selected one
            var coverUrl: String? = nil
            if let image = selectedCoverImage {
                savingStatus = "Uploading cover image..."
                coverUrl = try await ImageUploadService.shared.upload(image)
            }

            savingStatus = selectedCoverImage != nil ? "Saving album..." : "Fetching album art..."

            // Use tag editor array directly; convert genres from CSV
            let colorVariants: [String]? = colorVariantsArray.isEmpty ? nil : colorVariantsArray

            let genresArray: [String]? = genres.isEmpty ? nil : genres
                .split(separator: ",")
                .map { $0.trimmingCharacters(in: .whitespaces) }
                .filter { !$0.isEmpty }

            // Resolve vinyl size from picker
            let resolvedSize: Int? = {
                if selectedSizeOption == .other {
                    return Int(customSizeText)
                }
                return selectedSizeOption.inches
            }()

            // Use MediaCloset API to save the album (auto-fetches cover if none provided)
            let response = try await MediaClosetAPIClient.shared.saveAlbum(
                artist: artist,
                album: album,
                year: year,
                label: nil,
                colorVariants: colorVariants,
                genres: genresArray,
                coverUrl: coverUrl,
                size: resolvedSize
            )

            if response.success {
                Logger.ui.info("Album saved successfully")
                if let album = response.album {
                    Logger.ui.debug("Saved album: \(album.artist, privacy: .private) - \(album.album, privacy: .private), coverUrl: \(album.coverUrl ?? "none", privacy: .private)")
                }

                // TODO: Handle tracks separately - they're not part of the saveAlbum mutation yet
                // For now, we're just saving the album without tracks
                if !tracks.isEmpty {
                    Logger.ui.info("Tracks are not yet supported in saveAlbum mutation")
                }

                onSaved()
                dismiss()
            } else {
                // Show error from API
                let errorMessage = response.error ?? "Unknown error occurred"
                Logger.ui.error("Save failed: \(errorMessage, privacy: .private)")
                errorAlert = errorMessage
                showingErrorAlert = true
            }
        } catch {
            // Show network/connection error
            Logger.ui.error("Save error: \(String(describing: error), privacy: .private)")
            errorAlert = "Failed to save album: \(error.localizedDescription)"
            showingErrorAlert = true
        }

        isSaving = false
    }
    
    func handleBarcodeScanned(_ barcode: String) async {
        await MainActor.run {
            isFetchingBarcodeData = true
            barcodeErrorMessage = nil
            showBarcodeResult = false
        }

        do {
            let albumData = try await MediaClosetAPIClient.shared.fetchAlbumByBarcode(barcode: barcode)

            guard let albumData else {
                Logger.ui.debug("No album data found for barcode: \(barcode, privacy: .private)")
                await MainActor.run {
                    barcodeErrorMessage = "Album not found in MediaCloset. Try entering details manually."
                }
                return
            }

            await MainActor.run {
                var fieldsPopulated = 0

                if let fetchedArtist = albumData.artist, artist.isEmpty {
                    artist = fetchedArtist
                    fieldsPopulated += 1
                }
                if let fetchedAlbum = albumData.album, album.isEmpty {
                    album = fetchedAlbum
                    fieldsPopulated += 1
                }
                if let fetchedYear = albumData.year, year == nil {
                    year = fetchedYear
                    fieldsPopulated += 1
                }
                // Note: barcode lookup doesn't provide color variant info
                if let fetchedGenres = albumData.genres, genres.isEmpty {
                    genres = fetchedGenres.joined(separator: ", ")
                    fieldsPopulated += 1
                }

                showBarcodeResult = fieldsPopulated > 0

                if fieldsPopulated == 0 {
                    barcodeErrorMessage = "Album found but no new information could be added to empty fields"
                }
            }

            Logger.ui.debug("Populated form from MediaCloset API barcode lookup (source: \(albumData.source ?? "unknown", privacy: .public))")
            Logger.ui.debug("  Artist: \(albumData.artist ?? "nil", privacy: .private)")
            Logger.ui.debug("  Album: \(albumData.album ?? "nil", privacy: .private)")
            Logger.ui.debug("  Year: \(albumData.year?.description ?? "nil", privacy: .private)")
            Logger.ui.debug("  Label: \(albumData.label ?? "nil", privacy: .private)")
            Logger.ui.debug("  Genres: \(albumData.genres?.joined(separator: ", ") ?? "nil", privacy: .private)")
        } catch {
            Logger.ui.error("Barcode lookup failed: \(String(describing: error), privacy: .private)")
            await MainActor.run {
                barcodeErrorMessage = "Failed to fetch album: \(error.localizedDescription)"
            }
        }

        await MainActor.run {
            isFetchingBarcodeData = false
        }
    }

}
