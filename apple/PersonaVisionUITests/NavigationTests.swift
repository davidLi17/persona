import XCTest

final class NavigationTests: XCTestCase {
    override func setUp() {
        super.setUp()
        continueAfterFailure = false
    }

    @MainActor func testLightAssistantAndAgents() async throws {
        try await assistantAndAgents(appearance: "light")
    }

    @MainActor func testDarkAssistantAndAgents() async throws {
        try await assistantAndAgents(appearance: "dark")
    }

    @MainActor private func assistantAndAgents(appearance: String) async throws {
        // Recently Used puts the fixture widget near the top of the normal Agents list.
        let app = try VisionMockHub().launch(appearance: appearance, arguments: ["-dev.grouping", "recent"])
        defer { app.terminate() }

        let main = app.buttons["sidebar-main"].firstMatch
        let history = app.buttons["assistant-sidebar-button"].firstMatch
        XCTAssertTrue(history.waitForExistence(timeout: 30), "Expected the Assistant page after cold launch")
        if !main.wait(for: \.isHittable, toEqual: true, timeout: 3) { history.tap() }
        XCTAssertTrue(main.wait(for: \.isHittable, toEqual: true, timeout: 15))
        XCTAssertTrue(main.wait(for: \.isEnabled, toEqual: true, timeout: 15))
        main.tap()
        // A line from the configured main conversation's reply, absent from the sidebar preview.
        let mainReply = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "16:30 和李雷 1:1")).firstMatch
        XCTAssertTrue(mainReply.wait(for: \.isHittable, toEqual: true, timeout: 30), "Expected the Assistant main transcript")
        try await capture("assistant-main", appearance)

        let agents = app.buttons["Agents"].firstMatch
        XCTAssertTrue(agents.wait(for: \.isHittable, toEqual: true, timeout: 10))
        agents.tap()
        let widget = app.buttons.matching(NSPredicate(format: "identifier == 'agents.row' AND label CONTAINS %@",
                                                       "给天气 App 加主屏幕小组件")).firstMatch
        // The Needs You cards can put the first session below the fold in the sidebar.
        let list = app.collectionViews.firstMatch
        for _ in 0..<4 where !widget.wait(for: \.isHittable, toEqual: true, timeout: 2) {
            XCTAssertTrue(list.waitForExistence(timeout: 10), "Expected the Agents list")
            list.swipeUp()
        }
        XCTAssertTrue(widget.isHittable, "Expected the weather widget session in Agents")
        try await capture("agents-list", appearance)
        widget.tap()
        let agentReply = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "测试全部通过（48 个）")).firstMatch
        XCTAssertTrue(agentReply.wait(for: \.isHittable, toEqual: true, timeout: 30), "Expected the widget agent's transcript")
        try await capture("agent-chat", appearance)

        let assistant = app.buttons["Persona"].firstMatch
        XCTAssertTrue(assistant.wait(for: \.isHittable, toEqual: true, timeout: 10))
        assistant.tap()
        XCTAssertTrue(mainReply.wait(for: \.isHittable, toEqual: true, timeout: 20), "Return to the same Assistant main chat")
        XCTAssertFalse(agentReply.exists && agentReply.isHittable)
        try await capture("assistant-returned", appearance)
    }
}
