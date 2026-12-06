//
//  Views/Components/BarcodeScannerView.swift
//  MediaCloset
//
//  Created by Stephen Ward on 10/11/25.
//

import SwiftUI
import os
import AVFoundation

struct BarcodeScannerView: View {
    @Environment(\.dismiss) private var dismiss
    @State private var isScanning = false
    @State private var showingAlert = false
    @State private var alertMessage = ""
    
    let onBarcodeScanned: (String) -> Void
    
    var body: some View {
        NavigationStack {
            ZStack {
                // Camera preview
                BarcodeScannerRepresentable(
                    isScanning: $isScanning,
                    onBarcodeScanned: { barcode in
                        onBarcodeScanned(barcode)
                        dismiss()
                    }
                )
                .ignoresSafeArea()
                
                // Overlay with scanning frame
                VStack {
                    Spacer()
                    
                    VStack(spacing: 20) {
                        Text("Position barcode within the frame")
                            .foregroundColor(.white)
                            .font(.headline)
                            .multilineTextAlignment(.center)
                        
                        // Scanning frame
                        RoundedRectangle(cornerRadius: 20)
                            .stroke(Color.white, lineWidth: 3)
                            .frame(width: 250, height: 150)
                            .overlay(
                                // Corner indicators
                                VStack {
                                    HStack {
                                        CornerIndicator()
                                        Spacer()
                                        CornerIndicator()
                                    }
                                    Spacer()
                                    HStack {
                                        CornerIndicator()
                                        Spacer()
                                        CornerIndicator()
                                    }
                                }
                                .padding(10)
                            )
                    }
                    .padding()
                    .background(Color.black.opacity(0.7))
                    .cornerRadius(20)
                    
                    Spacer()
                }
            }
            .navigationTitle("Scan Barcode")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") {
                        dismiss()
                    }
                    .foregroundColor(.white)
                }
            }
            .alert("Scanning Error", isPresented: $showingAlert) {
                Button("OK") { }
            } message: {
                Text(alertMessage)
            }
            .onAppear {
                isScanning = true
            }
            .onDisappear {
                isScanning = false
            }
        }
    }
}

struct CornerIndicator: View {
    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 0) {
                Rectangle()
                    .fill(Color.white)
                    .frame(width: 20, height: 3)
                Rectangle()
                    .fill(Color.white)
                    .frame(width: 3, height: 20)
            }
        }
    }
}

struct BarcodeScannerRepresentable: UIViewRepresentable {
    @Binding var isScanning: Bool
    let onBarcodeScanned: (String) -> Void
    
    func makeUIView(context: Context) -> UIView {
        let view = UIView()
        let coordinator = context.coordinator
        
        // Store the view reference
        coordinator.containerView = view
        
        // Configure the camera session
        coordinator.setupCamera()
        
        return view
    }
    
    func updateUIView(_ uiView: UIView, context: Context) {
        let coordinator = context.coordinator

        // Update preview layer frame when view bounds change
        coordinator.updatePreviewLayerFrame()

        if isScanning {
            coordinator.startScanning()
        } else {
            coordinator.stopScanning()
        }
    }

    func makeCoordinator() -> Coordinator {
        Coordinator(self)
    }

    @MainActor
    final class Coordinator: NSObject, AVCaptureMetadataOutputObjectsDelegate {
        let parent: BarcodeScannerRepresentable
        private let camera = BarcodeCaptureSession()
        var previewLayer: AVCaptureVideoPreviewLayer?
        var containerView: UIView?
        private var isSessionConfigured = false

        init(_ parent: BarcodeScannerRepresentable) {
            self.parent = parent
            super.init()
        }

        func setupCamera() {
            // Check camera permission first
            switch AVCaptureDevice.authorizationStatus(for: .video) {
            case .authorized:
                configureCameraSession()
            case .notDetermined:
                AVCaptureDevice.requestAccess(for: .video) { [weak self] granted in
                    guard granted, let self else { return }
                    DispatchQueue.main.async {
                        self.configureCameraSession()
                    }
                }
            case .denied, .restricted:
                Logger.ui.error("Camera access denied")
            @unknown default:
                Logger.ui.error("Unknown camera authorization status")
            }
        }

        private func configureCameraSession() {
            camera.configure(metadataDelegate: self) { [weak self] in
                guard let self else { return }
                // Mark session as configured, then create the preview layer
                self.isSessionConfigured = true
                self.setupPreviewLayer()
            }
        }

        private func setupPreviewLayer() {
            guard let containerView = containerView else { return }

            let previewLayer = camera.makePreviewLayer()
            previewLayer.videoGravity = .resizeAspectFill
            previewLayer.frame = containerView.layer.bounds

            containerView.layer.addSublayer(previewLayer)
            self.previewLayer = previewLayer

            // Start the session only after everything is set up
            startSessionIfReady()
        }

        private func startSessionIfReady() {
            guard isSessionConfigured else { return }
            camera.start()
        }

        func updatePreviewLayerFrame() {
            guard let previewLayer = previewLayer,
                  let containerView = containerView else { return }

            previewLayer.frame = containerView.layer.bounds
        }

        func startScanning() {
            startSessionIfReady()
        }

        func stopScanning() {
            camera.stop()
        }

        // AVFoundation calls this on the queue given to setMetadataObjectsDelegate,
        // which is the main queue (see BarcodeCaptureSession.configure).
        nonisolated func metadataOutput(_ output: AVCaptureMetadataOutput, didOutput metadataObjects: [AVMetadataObject], from connection: AVCaptureConnection) {
            guard let readableObject = metadataObjects.first as? AVMetadataMachineReadableCodeObject,
                  let stringValue = readableObject.stringValue else { return }

            MainActor.assumeIsolated {
                // Stop scanning and return the barcode
                stopScanning()
                parent.onBarcodeScanned(stringValue)
            }
        }
    }
}

/// Owns the camera capture self.session. Its calls block, so they all run on a private
/// serial queue instead of the main thread, as AVFoundation recommends.
///
/// `@unchecked Sendable`: AVCaptureSession isn't `Sendable`. Every use of `session`
/// happens on `sessionQueue`, except `makePreviewLayer()`, which hands the session to
/// a preview layer on the main thread, as AVFoundation documents.
final class BarcodeCaptureSession: @unchecked Sendable {
    private let session = AVCaptureSession()
    private let sessionQueue = DispatchQueue(label: "com.alephnode.MediaCloset.barcode-capture", qos: .userInitiated)

    /// Adds the camera input and a barcode output whose results go to `metadataDelegate`
    /// on the main queue, then calls `onConfigured` on the main actor. If the camera
    /// can't be used, it logs the problem and doesn't call `onConfigured`.
    func configure(
        metadataDelegate: any AVCaptureMetadataOutputObjectsDelegate & Sendable,
        onConfigured: @escaping @MainActor @Sendable () -> Void
    ) {
        sessionQueue.async {
            self.session.beginConfiguration()

            // Set session preset
            if self.session.canSetSessionPreset(.high) {
                self.session.sessionPreset = .high
            }

            // Add video input
            guard let videoCaptureDevice = AVCaptureDevice.default(for: .video) else {
                Logger.ui.error("No video capture device available")
                self.session.commitConfiguration()
                return
            }

            do {
                let videoInput = try AVCaptureDeviceInput(device: videoCaptureDevice)
                if self.session.canAddInput(videoInput) {
                    self.session.addInput(videoInput)
                }
            } catch {
                Logger.ui.error("Error creating video input: \(String(describing: error), privacy: .private)")
                self.session.commitConfiguration()
                return
            }

            // Add metadata output
            let metadataOutput = AVCaptureMetadataOutput()
            if self.session.canAddOutput(metadataOutput) {
                self.session.addOutput(metadataOutput)

                metadataOutput.setMetadataObjectsDelegate(metadataDelegate, queue: DispatchQueue.main)
                metadataOutput.metadataObjectTypes = [
                    .ean8, .ean13, .pdf417, .qr, .code128, .code39, .code93, .upce
                ]
            }

            self.session.commitConfiguration()

            DispatchQueue.main.async {
                onConfigured()
            }
        }
    }

    /// A layer that shows what the camera sees.
    @MainActor
    func makePreviewLayer() -> AVCaptureVideoPreviewLayer {
        AVCaptureVideoPreviewLayer(session: session)
    }

    /// Starts the session if it isn't running.
    func start() {
        sessionQueue.async {
            if !self.session.isRunning {
                self.session.startRunning()
            }
        }
    }

    /// Stops the session if it's running.
    func stop() {
        sessionQueue.async {
            if self.session.isRunning {
                self.session.stopRunning()
            }
        }
    }
}
