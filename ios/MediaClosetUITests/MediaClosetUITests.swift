//
//  MediaClosetUITests.swift
//  MediaClosetUITests
//
//  Launch smoke test. It needs no server: the splash screen appears before any
//  network call, so it only checks that the app starts and draws its first screen.
//

import XCTest

final class MediaClosetUITests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
    }

    @MainActor
    func testLaunchShowsSplash() throws {
        let app = XCUIApplication()
        app.launch()

        XCTAssertTrue(app.wait(for: .runningForeground, timeout: 10))
        XCTAssertTrue(app.staticTexts["MediaCloset"].waitForExistence(timeout: 5))
    }
}
