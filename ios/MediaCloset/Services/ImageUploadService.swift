//
//  Services/ImageUploadService.swift
//  MediaCloset
//
//  Handles compressing and uploading cover images to S3 via presigned URLs.
//

import UIKit
import os

nonisolated enum ImageUploadError: LocalizedError {
    case compressionFailed
    case uploadFailed(statusCode: Int)
    case invalidResponse

    var errorDescription: String? {
        switch self {
        case .compressionFailed:
            return "Couldn't prepare this photo for upload. Please try a different photo."
        case .uploadFailed, .invalidResponse:
            return "The cover photo couldn't be uploaded. Please try again."
        }
    }
}

/// Compresses, uploads images to S3 via presigned URLs, and returns the public URL.
nonisolated final class ImageUploadService: Sendable {
    static let shared = ImageUploadService()
    private init() {}

    private let maxBytes = 500 * 1024 // 500 KB target
    private let maxDimension: CGFloat = 1200

    /// Uploads a UIImage to S3 and returns the permanent public URL.
    /// The image is resized to max 1200px and compressed to JPEG under 500 KB.
    /// `@concurrent` keeps the resizing and compression off the main actor.
    @concurrent func upload(_ image: UIImage) async throws -> String {
        Logger.images.debug("Step 1/4: Resizing image...")
        let resized = resize(image, maxDimension: maxDimension)

        Logger.images.debug("Step 2/4: Compressing to JPEG...")
        guard let data = compressToJPEG(resized, maxBytes: maxBytes) else {
            throw ImageUploadError.compressionFailed
        }
        Logger.images.debug("Compressed: \(data.count, privacy: .public) bytes (\(data.count / 1024, privacy: .public) KB)")

        Logger.images.debug("Step 3/4: Requesting presigned URL from backend...")
        let uploadInfo: MediaClosetAPIClient.ImageUploadURLResponse
        do {
            uploadInfo = try await MediaClosetAPIClient.shared.requestImageUploadURL(contentType: "image/jpeg")
        } catch {
            Logger.images.error("Failed to get presigned URL: \(String(describing: error), privacy: .private)")
            throw error
        }
        Logger.images.debug("Got presigned URL, imageUrl will be: \(uploadInfo.imageUrl, privacy: .private)")

        guard let uploadURL = URL(string: uploadInfo.uploadUrl) else {
            Logger.images.error("Invalid presigned upload URL")
            throw ImageUploadError.invalidResponse
        }

        Logger.images.debug("Step 4/4: Uploading \(data.count, privacy: .public) bytes to S3...")
        var request = URLRequest(url: uploadURL)
        request.httpMethod = "PUT"
        request.setValue("image/jpeg", forHTTPHeaderField: "Content-Type")
        request.setValue("\(data.count)", forHTTPHeaderField: "Content-Length")
        request.timeoutInterval = 30

        let response: URLResponse
        do {
            (_, response) = try await URLSession.shared.upload(for: request, from: data)
        } catch {
            Logger.images.error("S3 upload request failed: \(String(describing: error), privacy: .private)")
            throw MediaClosetAPIError.networkError(error)
        }

        guard let httpResponse = response as? HTTPURLResponse else {
            throw ImageUploadError.invalidResponse
        }

        guard (200...299).contains(httpResponse.statusCode) else {
            Logger.images.error("S3 upload failed with status: \(httpResponse.statusCode, privacy: .public)")
            throw ImageUploadError.uploadFailed(statusCode: httpResponse.statusCode)
        }

        Logger.images.info("Upload complete: \(uploadInfo.imageUrl, privacy: .private)")
        return uploadInfo.imageUrl
    }

    // MARK: - Private Helpers

    /// Resizes an image so neither dimension exceeds the given limit.
    private func resize(_ image: UIImage, maxDimension: CGFloat) -> UIImage {
        let size = image.size
        guard size.width > maxDimension || size.height > maxDimension else { return image }

        let scale = min(maxDimension / size.width, maxDimension / size.height)
        let newSize = CGSize(width: size.width * scale, height: size.height * scale)

        let renderer = UIGraphicsImageRenderer(size: newSize)
        return renderer.image { _ in
            image.draw(in: CGRect(origin: .zero, size: newSize))
        }
    }

    /// Progressively lowers JPEG quality to fit under the byte limit.
    private func compressToJPEG(_ image: UIImage, maxBytes: Int) -> Data? {
        var quality: CGFloat = 0.85
        while quality >= 0.1 {
            if let data = image.jpegData(compressionQuality: quality), data.count <= maxBytes {
                return data
            }
            quality -= 0.1
        }
        // Last resort: lowest quality
        return image.jpegData(compressionQuality: 0.1)
    }
}
