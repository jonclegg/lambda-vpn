import XCTest

final class MapTests: XCTestCase {
    @MainActor
    func testLocationSelection() throws {
        let file = try XCTUnwrap(Bundle(for: Self.self).url(forResource: "Locations", withExtension: "json"))
        let locations = try JSONDecoder().decode([String: [String: String]].self, from: Data(contentsOf: file))
        let required = ["eu-north-1", "eu-central-1", "europe-north2", "europe-west3"]
        try XCTSkipUnless(required.allSatisfy { locations[$0] != nil }, "Requires Sweden and Germany on both providers")
        let app = XCUIApplication()
        app.launch()
        let country = app.buttons["exitLocation"]
        XCTAssertTrue(country.waitForExistence(timeout: 5))
        func selectSweden() {
            country.tap()
            XCTAssertTrue(app.navigationBars["Exit location"].waitForExistence(timeout: 3))
            app.collectionViews.buttons["Sweden"].tap()
            XCTAssertTrue(app.staticTexts["Stockholm"].waitForExistence(timeout: 3))
        }
        selectSweden()
        app.buttons["Frankfurt"].tap()
        XCTAssertTrue(app.staticTexts["Frankfurt"].waitForExistence(timeout: 3))
        XCTAssertEqual(country.label, "Germany")
        selectSweden()
        let provider = app.descendants(matching: .any)["exitProvider"]
        let other = provider.label.contains("AWS") ? "Google Cloud" : "AWS"
        provider.tap()
        app.buttons[other].tap()
        XCTAssertTrue(provider.label.contains(other))
        XCTAssertEqual(country.label, "Sweden")
    }
}
