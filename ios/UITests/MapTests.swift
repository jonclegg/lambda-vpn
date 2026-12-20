import XCTest

final class MapTests: XCTestCase {
    @MainActor
    func testLocationSelection() throws {
        let app = XCUIApplication()
        app.launchArguments = ["-region", "eu-north-1"]
        app.launch()
        try XCTSkipUnless(app.buttons["Sweden"].waitForExistence(timeout: 5) && app.buttons["Frankfurt"].exists,
                          "Requires Swedish and German AWS exits")
        app.buttons["Frankfurt"].tap()
        XCTAssertTrue(app.buttons["Germany"].waitForExistence(timeout: 3))
        app.buttons["Germany"].tap()
        XCTAssertTrue(app.navigationBars["Exit location"].waitForExistence(timeout: 3))
        app.buttons.matching(NSPredicate(format: "label CONTAINS 'Sweden'")).firstMatch.tap()
        XCTAssertTrue(app.staticTexts["Stockholm"].waitForExistence(timeout: 3))
        let provider = app.buttons.matching(NSPredicate(format: "label CONTAINS 'AWS'")).firstMatch
        if provider.exists && provider.isEnabled {
            provider.tap()
            if app.buttons["Google Cloud"].waitForExistence(timeout: 2) {
                app.buttons["Google Cloud"].tap()
                XCTAssertTrue(app.buttons["Sweden"].exists)
            }
        }
    }
}
