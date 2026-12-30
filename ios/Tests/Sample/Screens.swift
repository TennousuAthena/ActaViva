import UIKit
import XCTest

@MainActor
final class Screens: XCTestCase {
    let app = XCUIApplication()
    let device = XCUIDevice.shared

    private func launch(actions: Bool = false, dark: Bool = false) {
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN"]
        if actions { app.launchArguments.append("-actions") }
        if dark { app.launchArguments += ["-appearance", "dark"] }
        app.launch()
        XCTAssertTrue(app.staticTexts["官网上线周会"].waitForExistence(timeout: 8))
    }

    private func capture(_ name: String) {
        let screenshot = XCUIScreen.main.screenshot()
        if name.hasSuffix("-dark"), let image = screenshot.image.cgImage {
            // A relaunched test app can miss a system appearance change.
            let context = CGContext(data: nil, width: 1, height: 1, bitsPerComponent: 8, bytesPerRow: 0,
                                    space: CGColorSpaceCreateDeviceGray(), bitmapInfo: CGImageAlphaInfo.none.rawValue)
            context?.interpolationQuality = .high
            context?.draw(image, in: CGRect(x: 0, y: 0, width: 1, height: 1))
            XCTAssertLessThan(context?.data?.load(as: UInt8.self) ?? 255, 128, name)
        }
        let shot = XCTAttachment(data: screenshot.pngRepresentation, uniformTypeIdentifier: "public.png")
        shot.name = name
        shot.lifetime = .keepAlways
        add(shot)
    }

    func testBrowse() async throws {
        continueAfterFailure = false
        device.appearance = .light
        device.orientation = .portrait
        defer { device.appearance = .light; device.orientation = .portrait }
        launch()
        if UIDevice.current.userInterfaceIdiom == .pad {
            capture("ipad-home-portrait")
            device.orientation = .landscapeLeft
            XCTAssertTrue(app.buttons["ToggleSidebar"].waitForExistence(timeout: 5))
            try await Task.sleep(for: .milliseconds(900))
            capture("ipad-home-sidebar-landscape")
            app.staticTexts["官网上线周会"].firstMatch.tap()
            XCTAssertTrue(app.buttons["00:14"].waitForExistence(timeout: 5))
            XCTAssertTrue(app.staticTexts["原文"].exists)
            capture("ipad-recording-landscape")
        } else {
            app.staticTexts["官网上线周会"].firstMatch.tap()
            XCTAssertTrue(app.buttons["00:14"].waitForExistence(timeout: 5))
            try await Task.sleep(for: .milliseconds(600))
            capture("iphone-notes-light")
            launch(dark: true)
            app.staticTexts["官网上线周会"].firstMatch.tap()
            XCTAssertTrue(app.buttons["00:14"].waitForExistence(timeout: 5))
            try await Task.sleep(for: .milliseconds(600))
            capture("iphone-notes-dark")
            app.buttons["00:14"].firstMatch.tap()
            app.segmentedControls.buttons["原文"].tap()
            XCTAssertTrue(app.buttons["暂停"].waitForExistence(timeout: 5))
            try await Task.sleep(for: .milliseconds(450))
            capture("iphone-transcript-dark")
            app.buttons["暂停"].tap()
            launch()
            app.staticTexts["官网上线周会"].firstMatch.tap()
            XCTAssertTrue(app.buttons["00:14"].waitForExistence(timeout: 5))
            app.buttons["00:14"].firstMatch.tap()
            app.segmentedControls.buttons["原文"].tap()
            XCTAssertTrue(app.buttons["暂停"].waitForExistence(timeout: 5))
            try await Task.sleep(for: .milliseconds(450))
            capture("iphone-transcript-light")
            app.buttons["暂停"].tap()
            XCTAssertTrue(app.buttons["播放"].exists)
            app.buttons["前进 15 秒"].tap()
            app.buttons["后退 15 秒"].tap()
            app.sliders.firstMatch.adjust(toNormalizedSliderPosition: 0.75)
            let position = app.sliders.firstMatch.value as? String
            XCTAssertNotEqual(position, "00:00")
            app.swipeUp()
            app.swipeUp()
            capture("iphone-transcript-end")
            launch()
            let start = app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.72))
            start.press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.40)), withVelocity: .slow, thenHoldForDuration: 0.1)
            try await Task.sleep(for: .milliseconds(650))
            capture("iphone-home-collapsed")
            let title = app.navigationBars.staticTexts["录音"].firstMatch.frame
            XCTAssertGreaterThan(title.minX, 80)
            XCTAssertEqual(title.midX, app.frame.midX, accuracy: 12)
            XCTAssertEqual(title.midY, locate("library-add").frame.midY, accuracy: 8)
            XCTAssertLessThan(title.height, 36)
            XCTAssertTrue(app.searchFields.firstMatch.isHittable)
            app.swipeUp()
            app.swipeUp()
            try await Task.sleep(for: .milliseconds(550))
            capture("iphone-home-end")
        }
    }
}

extension Screens {
    func testLiveActivity() async throws {
        try XCTSkipIf(UIDevice.current.userInterfaceIdiom == .pad)
        continueAfterFailure = false
        let system = XCUIApplication(bundleIdentifier: "com.apple.springboard")
        func point(_ x: CGFloat, _ y: CGFloat) -> XCUICoordinate {
            system.coordinate(withNormalizedOffset: CGVector(dx: x, dy: y))
        }
        func allowActivity() {
            // Only the activity card on this disposable simulator. Never authorize a microphone.
            for (question, answer) in [("Allow Live Activities from ActaViva?", "Allow"),
                                       ("Do you want to continue to allow Live Activities from ActaViva?", "Always Allow")] {
                if system.staticTexts[question].exists && system.buttons[answer].exists { system.buttons[answer].tap() }
            }
        }
        for mode in ["recording", "interrupted", "stale"] {
            let interrupted = mode == "interrupted", stale = mode == "stale"
            app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN", "-recording"]
            if mode != "recording" { app.launchArguments.append("-" + mode) }
            app.launch()
            XCTAssertTrue(app.buttons["停止"].waitForExistence(timeout: 8))
            try await Task.sleep(for: .seconds(1))
            device.press(.home)
            try await Task.sleep(for: .seconds(4))
            if mode == "recording" {
                // Resolve only SpringBoard's Live Activities prompt on this disposable simulator.
                point(0.25, 0.001).press(forDuration: 0.1, thenDragTo: point(0.25, 0.88))
                try await Task.sleep(for: .seconds(1))
                allowActivity()
                point(0.5, 0.997).press(forDuration: 0.04, thenDragTo: point(0.5, 0.20))
                try await Task.sleep(for: .seconds(2))
                capture("iphone-activity-compact")
            }
            let label = stale ? "Open app" : interrupted ? "Interrupted" : "Recording"
            // The system can remove stale activities from the Island.
            if !stale {
                point(0.5, 0.035).press(forDuration: 1)
                try await Task.sleep(for: .milliseconds(800))
                XCTAssertTrue(system.staticTexts[label].waitForExistence(timeout: 4))
                capture(interrupted ? "iphone-activity-interrupted" : "iphone-activity-expanded")
                point(0.5, 0.6).tap()
            }
            point(0.25, 0.001).press(forDuration: 0.1, thenDragTo: point(0.25, 0.88))
            try await Task.sleep(for: .seconds(1))
            let card = system.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", label)).firstMatch
            XCTAssertTrue(card.waitForExistence(timeout: 4))
            allowActivity()
            try await Task.sleep(for: .milliseconds(550))
            capture(stale ? "iphone-activity-lock-stale" : interrupted ? "iphone-activity-lock-interrupted" : "iphone-activity-lock")
            if stale {
                XCTAssertFalse(system.staticTexts["Interrupted"].exists)
                XCTAssertFalse(system.buttons["Pause"].exists)
                system.buttons["Stop"].firstMatch.tap()
                XCTAssertTrue(card.waitForNonExistence(timeout: 6))
            } else if !interrupted {
                system.buttons["Pause"].firstMatch.tap()
                XCTAssertTrue(system.staticTexts["Paused"].waitForExistence(timeout: 5))
                try await Task.sleep(for: .milliseconds(550))
                capture("iphone-activity-lock-paused")
                system.buttons["Keep recording"].firstMatch.tap()
                XCTAssertTrue(system.staticTexts["Recording"].waitForExistence(timeout: 5))
            } else {
                system.buttons["Stop"].firstMatch.tap()
                XCTAssertTrue(system.staticTexts["Interrupted"].waitForNonExistence(timeout: 6))
            }
            point(0.5, 0.997).press(forDuration: 0.04, thenDragTo: point(0.5, 0.20))
            app.activate()
            if !interrupted && !stale {
                XCTAssertTrue(app.buttons["停止"].firstMatch.waitForExistence(timeout: 4))
                app.buttons["停止"].firstMatch.tap()
            }
            XCTAssertTrue(app.buttons["停止"].firstMatch.waitForNonExistence(timeout: 6))
        }
    }

    func testTitles() throws {
        try XCTSkipIf(UIDevice.current.userInterfaceIdiom == .pad)
        continueAfterFailure = false
        launch()
        let title = app.navigationBars.staticTexts["录音"].firstMatch
        XCTAssertTrue(title.waitForExistence(timeout: 5))
        XCTAssertLessThan(title.frame.minX, 48)
        XCTAssertGreaterThan(app.searchFields.firstMatch.frame.minY, title.frame.midY)
        for (name, empty) in [("待办", "问客服，确认短信谁来发"), ("问答", "未设置大模型"), ("声纹", "此设备暂不支持")] {
            app.tabBars.buttons[name].firstMatch.tap()
            XCTAssertTrue(app.navigationBars[name].waitForExistence(timeout: 4))
            XCTAssertTrue(app.staticTexts[empty].firstMatch.waitForExistence(timeout: 4))
            capture("iphone-tab-" + name)
        }
    }

    func testLongTranscriptDuringProcessing() throws {
        try XCTSkipIf(UIDevice.current.userInterfaceIdiom == .pad)
        continueAfterFailure = false
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN", "-long"]
        app.launch()
        let row = app.staticTexts["两小时原文"].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 6))
        row.tap()
        let first = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "第 1 段。")).firstMatch
        XCTAssertTrue(first.waitForExistence(timeout: 5))
        app.swipeUp()
        app.swipeUp()
        app.swipeUp()
        XCTAssertFalse(first.exists && first.isHittable)
        XCTAssertTrue(app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "周五开放报名")).firstMatch.exists)
    }

    func testManualScrollStopsFollowing() async throws {
        try XCTSkipIf(UIDevice.current.userInterfaceIdiom == .pad)
        continueAfterFailure = false
        launch()
        app.staticTexts["官网上线周会"].firstMatch.tap()
        XCTAssertTrue(app.buttons["00:14"].waitForExistence(timeout: 5))
        app.segmentedControls.buttons["原文"].tap()
        app.buttons["播放"].tap()
        app.swipeUp()
        app.swipeUp()
        let last = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "今天就到这")).firstMatch
        XCTAssertTrue(last.isHittable)
        let before = app.sliders.firstMatch.value as? String
        try await Task.sleep(for: .seconds(12)) // advance into another sentence
        XCTAssertNotEqual(before, app.sliders.firstMatch.value as? String)
        XCTAssertTrue(last.isHittable)
        app.buttons["暂停"].tap()
        app.sliders.firstMatch.adjust(toNormalizedSliderPosition: 0.04)
        try await Task.sleep(for: .milliseconds(700))
        let first = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "人齐了")).firstMatch
        XCTAssertTrue(first.waitForExistence(timeout: 2) && first.isHittable, "position \(String(describing: app.sliders.firstMatch.value))")
        app.swipeUp()
        app.swipeUp()
        XCTAssertTrue(last.isHittable)
        app.buttons["后退 15 秒"].firstMatch.tap()
        XCTAssertEqual(app.sliders.firstMatch.value as? String, "00:00")
        XCTAssertTrue(first.waitForExistence(timeout: 2) && first.isHittable)
        try await shot("transcript-return")
    }

    func testRecordingControlsOnDetail() throws {
        try XCTSkipIf(UIDevice.current.userInterfaceIdiom == .pad)
        continueAfterFailure = false
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN", "-recording", "-controls"]
        app.launch()
        XCTAssertTrue(app.buttons["停止"].waitForExistence(timeout: 6))
        app.buttons["设置"].tap()
        XCTAssertTrue(app.buttons["完成"].waitForExistence(timeout: 4))
        XCTAssertTrue(app.buttons["停止"].firstMatch.isHittable)
        app.buttons["完成"].tap()
        app.staticTexts["官网上线周会"].firstMatch.tap()
        XCTAssertTrue(app.segmentedControls.firstMatch.waitForExistence(timeout: 4))
        XCTAssertFalse(app.sliders.firstMatch.exists)
        app.buttons["暂停"].tap()
        app.buttons["继续录音"].tap()
        app.buttons["停止"].tap()
        XCTAssertTrue(app.sliders.firstMatch.waitForExistence(timeout: 6))
    }

    func testLibraryActions() throws {
        try XCTSkipIf(UIDevice.current.userInterfaceIdiom == .pad)
        continueAfterFailure = false
        launch(actions: true)
        let search = app.searchFields.firstMatch
        search.tap()
        search.typeText("library")
        XCTAssertTrue(app.staticTexts["未找到「library」"].waitForExistence(timeout: 5))
        XCTAssertTrue(search.isHittable)
        launch(actions: true)
        let row = app.staticTexts["城市声音采集"].firstMatch
        row.press(forDuration: 0.8)
        app.buttons["改名"].firstMatch.tap()
        let field = app.alerts.textFields.firstMatch
        field.tap()
        field.typeText("2")
        app.alerts.buttons["保存"].tap()
        let renamed = app.staticTexts["城市声音采集2"].firstMatch
        XCTAssertTrue(renamed.waitForExistence(timeout: 4))
        renamed.swipeLeft()
        app.buttons["移动"].firstMatch.tap()
        app.buttons["学习"].firstMatch.tap()
        app.buttons["筛选录音"].firstMatch.tap()
        app.buttons["会议"].firstMatch.tap()
        XCTAssertTrue(renamed.waitForNonExistence(timeout: 4))
        launch(actions: true)
        renamed.press(forDuration: 0.8)
        app.buttons["删除"].firstMatch.tap()
        app.alerts.buttons["取消"].tap()
        XCTAssertTrue(renamed.exists)
        renamed.press(forDuration: 0.8)
        app.buttons["删除"].firstMatch.tap()
        app.alerts.buttons["删除"].tap()
        XCTAssertTrue(renamed.waitForNonExistence(timeout: 5))
    }
}

extension Screens {
    private var pad: Bool { UIDevice.current.userInterfaceIdiom == .pad }
    private func openPages(_ arguments: [String], english: Bool = false) {
        continueAfterFailure = false
        app.launchArguments = ["-AppleLanguages", english ? "(en)" : "(zh-Hans)", "-AppleLocale", english ? "en_US" : "zh_CN"] + arguments
        app.launch()
        XCTAssertTrue(app.buttons[english ? "Settings" : "设置"].firstMatch.waitForExistence(timeout: 8))
    }
    private func tab(_ title: String) {
        let button = app.tabBars.buttons[title].firstMatch
        if button.exists { button.tap() }
        else if app.buttons[title].firstMatch.exists { app.buttons[title].firstMatch.tap() }
        else { app.staticTexts[title].firstMatch.tap() }
    }
    private func shot(_ name: String) async throws {
        try await Task.sleep(for: .milliseconds(700))
        capture((pad ? "ipad-" : "iphone-") + name)
    }
    private func locate(_ id: String) -> XCUIElement {
        app.descendants(matching: .any).matching(identifier: id).firstMatch
    }

    func testPages() async throws {
        device.appearance = .light
        defer { device.appearance = .light; device.orientation = .portrait }
        let cases = pad ? ["portrait", "split", "english", "largest-type", "landscape"] : ["light", "dark", "empty", "english", "largest-type"]
        for mode in cases {
            device.appearance = .light
            device.orientation = mode == "landscape" || mode == "split" ? .landscapeLeft : .portrait
            let en = mode == "english", empty = mode == "empty"
            var args = [empty ? "-empty" : "-chat"]
            if mode == "dark" { args += ["-appearance", "dark"] }
            if mode == "split" { args.append("-split") }
            if mode == "largest-type" { args += ["-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"] }
            openPages(args, english: en)
            app.buttons[en ? "Settings" : "设置"].firstMatch.tap()
            XCTAssertTrue(app.buttons[en ? "Done" : "完成"].waitForExistence(timeout: 4))
            if empty { locate("model-settings").tap() }
            try await shot("settings-" + mode)
            if empty { app.navigationBars.buttons.firstMatch.tap() }
            app.buttons[en ? "Done" : "完成"].firstMatch.tap()
            tab(en ? "To-dos" : "待办")
            XCTAssertTrue((empty ? app.staticTexts["暂无待办"].firstMatch : locate("todo-evidence")).waitForExistence(timeout: 5))
            try await shot("todos-" + mode)
            tab(en ? "Ask" : "问答")
            if empty { XCTAssertTrue(app.staticTexts["暂无录音"].firstMatch.waitForExistence(timeout: 4)) }
            else {
                let field = app.textFields["question"]
                XCTAssertTrue(field.waitForExistence(timeout: 4))
                if mode == "light" || mode == "dark" || mode == "landscape" {
                    if app.buttons["「官网上线周会」有哪些要点？"].firstMatch.exists {
                        app.buttons["「官网上线周会」有哪些要点？"].firstMatch.tap()
                    } else { field.tap(); field.typeText("Launch?") }
                    field.typeText("\n")
                    let answered = locate("citation-R1:L4").waitForExistence(timeout: 6)
                    if !answered { try await shot("ask-failure") }
                    XCTAssertTrue(answered)
                }
            }
            try await shot("ask-" + mode)
            if mode == "light" {
                let citation = locate("citation-R1:L4")
                let timestamp = citation.value as? String
                XCTAssertNotNil(timestamp)
                XCTAssertNotEqual(timestamp, "00:00")
                citation.tap()
                XCTAssertTrue(app.sliders.firstMatch.waitForExistence(timeout: 4))
                XCTAssertEqual(app.sliders.firstMatch.value as? String, timestamp)
                try await shot("ask-citation")
            }
        }
    }

    func testExternalKeyboard() async throws {
        try XCTSkipUnless(pad)
        defer { device.orientation = .portrait }
        device.orientation = .landscapeLeft
        openPages(["-chat"], english: true)
        tab("Ask")
        let field = app.textFields["question"]
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        field.tap()
        for key in ["w", "h", "e", "n"] { field.typeKey(key, modifierFlags: []) }
        let question = try XCTUnwrap(field.value as? String)
        XCTAssertEqual(question.lowercased(), "when")
        // iPadOS 27 simulator accepts the physical line-feed key. XCUIKeyboardKeyReturn leaves the draft in place.
        field.typeKey("\n", modifierFlags: [])
        let sent = app.staticTexts[question].firstMatch.waitForExistence(timeout: 5)
        if !sent { try await shot("ask-shortcut-failure") }
        XCTAssertTrue(sent)
        XCTAssertTrue(locate("citation-R1:L4").waitForExistence(timeout: 5))
        try await shot("ask-keyboard")
    }

    func testSettingsConsent() async throws {
        try XCTSkipIf(pad)
        device.appearance = .light
        openPages(["-chat"])
        app.buttons["设置"].firstMatch.tap()
        locate("model-settings").tap()
        XCTAssertTrue(locate("chat-service").waitForExistence(timeout: 5))
        try await shot("settings-models")
        locate("chat-service").tap()
        let model = app.textFields["model"]
        XCTAssertTrue(model.waitForExistence(timeout: 5))
        model.tap(); model.typeText("401")
        app.buttons["保存"].firstMatch.tap()
        XCTAssertTrue(app.alerts.buttons["同意并保存"].waitForExistence(timeout: 5))
        try await shot("settings-consent")
        app.alerts.buttons["同意并保存"].tap()
        XCTAssertTrue(app.buttons["仍然保存"].waitForExistence(timeout: 5))
        app.swipeUp()
        try await shot("settings-error")
        app.buttons["取消"].firstMatch.tap()
    }

    func testTodoActionsAndSingleQuestion() async throws {
        try XCTSkipIf(pad)
        openPages(["-chat"])
        tab("待办")
        let row = locate("todo-evidence")
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        locate("check-todo").tap()
        XCTAssertTrue(app.staticTexts["全部已完成"].firstMatch.waitForExistence(timeout: 4))
        app.segmentedControls.buttons["已完成"].tap()
        locate("check-todo").tap()
        app.segmentedControls.buttons["未完成"].tap()
        row.swipeLeft()
        app.buttons["移出待办"].firstMatch.tap()
        app.buttons["撤销移出待办"].firstMatch.tap()
        XCTAssertTrue(row.waitForExistence(timeout: 4))
        row.tap()
        XCTAssertTrue(app.sliders.firstMatch.waitForExistence(timeout: 5))
        XCTAssertNotEqual(app.sliders.firstMatch.value as? String, "00:00")
        app.buttons["更多"].firstMatch.tap()
        app.buttons["只问这条录音"].firstMatch.tap()
        let field = app.textFields["question"]
        XCTAssertTrue(field.waitForExistence(timeout: 5))
        field.tap(); field.typeText("When?\n")
        XCTAssertTrue(locate("citation-L4").waitForExistence(timeout: 5))
        try await shot("ask-single")
    }
}

extension Screens {
    func testSettingsSections() async throws {
        try XCTSkipIf(pad)
        device.appearance = .light
        openPages(["-chat"])
        app.buttons["设置"].firstMatch.tap()
        for (menu, expected, name) in [("通用", "系统云备份", "general"), ("词表", "暂无词条", "words"), ("类型和标签", "课堂", "categories"), ("关于", "官网", "about")] {
            let item = app.staticTexts[menu].firstMatch
            XCTAssertTrue(item.waitForExistence(timeout: 4))
            item.tap()
            let label = app.descendants(matching: .any).matching(NSPredicate(format: "label == %@", expected)).firstMatch
            let loaded = label.waitForExistence(timeout: 5)
            try await shot("settings-" + name)
            XCTAssertTrue(loaded)
            if name == "general" {
                let backup = app.switches.firstMatch
                XCTAssertEqual(backup.value as? String, "0")
                // SwiftUI exposes the entire labeled row as the switch. Tap the thumb.
                backup.coordinate(withNormalizedOffset: CGVector(dx: 0.92, dy: 0.5)).tap()
                let prompt = app.alerts.buttons["开启"].waitForExistence(timeout: 4)
                try await shot("settings-backup")
                XCTAssertTrue(prompt)
                app.alerts.buttons["取消"].tap()
                XCTAssertEqual(backup.value as? String, "0")
            }
            app.navigationBars.buttons.firstMatch.tap()
        }
    }
}

extension Screens {
    func testWindowedPages() async throws {
        try XCTSkipUnless(pad)
        defer { device.orientation = .portrait }
        device.orientation = .landscapeLeft
        openPages(["-chat"])
        let window = app.windows.firstMatch
        let full = window.frame.width
        let corner = window.coordinate(withNormalizedOffset: CGVector(dx: 0.993, dy: 0.991))
        let half = window.coordinate(withNormalizedOffset: CGVector(dx: 0.50, dy: 0.96))
        corner.press(forDuration: 0.08, thenDragTo: half, withVelocity: .slow, thenHoldForDuration: 0.4)
        try await Task.sleep(for: .seconds(1))
        try await shot("window-resize")
        try XCTSkipUnless(window.frame.width < full * 0.8, "Window resizing unavailable. Compact column exercised separately.")
        app.buttons["设置"].firstMatch.tap()
        try await shot("settings-windowed")
        app.buttons["完成"].firstMatch.tap()
        tab("待办")
        XCTAssertTrue(locate("todo-evidence").waitForExistence(timeout: 5))
        try await shot("todos-windowed")
        tab("问答")
        XCTAssertTrue(app.textFields["question"].waitForExistence(timeout: 5))
        try await shot("ask-windowed")
    }
}

extension Screens {
    func testLivePages() async throws {
        device.appearance = .light
        defer { device.orientation = .portrait }
        if pad { device.orientation = .landscapeLeft }
        for mode in (pad ? ["landscape", "largest-type", "english"] : ["light", "dark", "empty", "interrupted", "english", "largest-type", "audio-only"]) {
            let english = mode == "english"
            var args = ["-recording"]
            if mode != "audio-only" { args.append("-preview") }
            if mode == "dark" { args += ["-appearance", "dark"] }
            if mode == "empty" { args.append("-silent-preview") }
            if mode == "interrupted" { args.append("-speech-error") }
            if mode == "largest-type" { args += ["-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"] }
            openPages(args, english: english)
            let control = app.buttons["show-recording"].firstMatch
            XCTAssertTrue(control.waitForExistence(timeout: 5))
            control.tap()
            XCTAssertTrue(app.buttons[english ? "Back" : "返回"].firstMatch.waitForExistence(timeout: 5))
            try await shot("live-" + mode)
            switch mode {
            case "audio-only":
                XCTAssertTrue(app.staticTexts["录完后转写"].exists)
                XCTAssertFalse(app.segmentedControls.firstMatch.exists)
            case "empty": XCTAssertTrue(app.staticTexts["等待发言"].exists)
            case "interrupted":
                XCTAssertTrue(app.staticTexts["实时转写中断，录音不受影响"].exists)
                app.buttons["重试"].tap()
                XCTAssertTrue(locate("draft").waitForExistence(timeout: 4))
            case "light", "landscape":
                XCTAssertTrue(locate("draft").waitForExistence(timeout: 4))
                app.buttons["返回"].firstMatch.tap()
                XCTAssertTrue(control.waitForExistence(timeout: 5))
                control.tap()
                app.buttons["暂停"].firstMatch.tap()
                app.buttons["继续"].firstMatch.tap()
                app.segmentedControls.buttons["要点"].firstMatch.tap()
                try await shot("live-highlights")
                for index in [1, 2, 3, 5] { XCTAssertTrue(locate("point-" + String(index)).exists) }
                app.segmentedControls.buttons["思维导图"].firstMatch.tap()
                try await shot("live-map")
                let point = locate("point-1")
                XCTAssertTrue(point.waitForExistence(timeout: 5))
                point.tap()
                XCTAssertTrue(app.buttons["回到最新"].firstMatch.waitForExistence(timeout: 4))
                try await shot("live-jump")
            default: break
            }
            app.buttons[english ? "Stop" : "停止"].firstMatch.tap()
            let playable = app.sliders.firstMatch.waitForExistence(timeout: 12)
            if !playable { try await shot("live-playback-failure") }
            XCTAssertTrue(playable)
            if mode == "audio-only" {
                XCTAssertFalse(app.segmentedControls.buttons["思维导图"].firstMatch.exists)
                XCTAssertFalse(locate("speaker-1").exists)
                try await shot("recording-empty")
            } else if mode == "interrupted" {
                XCTAssertTrue(app.descendants(matching: .any)["实时转写片段"].firstMatch.waitForExistence(timeout: 4))
                try await shot("live-partial")
            } else if mode == "light" || mode == "landscape" {
                XCTAssertTrue(app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "今天讨论一下官网上线")).firstMatch.waitForExistence(timeout: 4))
                try await shot("live-saved")
            }
        }
    }
}

extension Screens {
    func testPendingQuestionSurvivesNavigation() async throws {
        try XCTSkipIf(pad)
        openPages(["-chat"])
        tab("问答")
        let field = app.textFields["question"]
        XCTAssertTrue(field.waitForExistence(timeout: 4))
        field.tap(); field.typeText("When?\n")
        let cite = locate("citation-R1:L4")
        XCTAssertTrue(cite.waitForExistence(timeout: 5))
        field.tap(); field.typeText("Slow\n")
        XCTAssertTrue(app.buttons["停止"].firstMatch.waitForExistence(timeout: 3))
        tab("待办")
        tab("问答")
        XCTAssertTrue(app.buttons["停止"].firstMatch.exists)
        cite.coordinate(withNormalizedOffset: CGVector(dx: 0.8, dy: 0.5)).tap()
        XCTAssertTrue(app.sliders.firstMatch.waitForExistence(timeout: 5))
        app.navigationBars.buttons.firstMatch.tap()
        let answer = app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "延迟回答已完成")).firstMatch
        XCTAssertTrue(answer.waitForExistence(timeout: 10))
        try await shot("ask-followup")
        field.tap(); field.typeText("Slow\n")
        app.buttons["停止"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["已停止"].firstMatch.waitForExistence(timeout: 4))
    }
}

extension Screens {
    private func feature(_ mode: String, args: [String] = ["-features"]) {
        var options = args
        if mode == "dark" { options += ["-appearance", "dark"] }
        if mode == "largest-type" { options += ["-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"] }
        openPages(options, english: mode == "english")
    }
    private func recording(_ mode: String) {
        feature(mode)
        let row = app.staticTexts["官网上线周会"].firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 5))
        row.tap()
        XCTAssertTrue(app.sliders.firstMatch.waitForExistence(timeout: 6))
    }
    private var featureModes: [String] { pad ? ["landscape"] : ["light", "dark", "english", "largest-type"] }
    func testMapAndEditor() async throws {
        device.appearance = .light
        if pad { device.orientation = .landscapeLeft }
        defer { device.orientation = .portrait }
        for mode in featureModes {
            let en = mode == "english"
            recording(mode)
            app.segmentedControls.buttons[en ? "Mind map" : "思维导图"].firstMatch.tap()
            XCTAssertTrue(locate("point-1").waitForExistence(timeout: 5))
            try await shot("map-" + mode)
            if mode == "light" || pad {
                app.buttons["放大"].firstMatch.tap()
                try await shot("map-zoom")
                app.buttons["缩小"].firstMatch.tap()
                locate("point-1").tap()
                let line = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "设计稿昨天")).firstMatch
                XCTAssertTrue(line.waitForExistence(timeout: 4))
                XCTAssertNotEqual(app.sliders.firstMatch.value as? String, "00:00")
                try await shot("map-jump")
                line.press(forDuration: 0.8)
                app.buttons["拆分"].firstMatch.tap()
                XCTAssertTrue(locate("part-1").waitForExistence(timeout: 4))
                try await shot("edit-split")
                app.buttons["保存"].firstMatch.tap()
                let undo = app.buttons["撤销上次修改"].firstMatch
                XCTAssertTrue(undo.waitForExistence(timeout: 5))
                if !undo.isHittable { app.swipeDown() }
                try await shot("edit-undo")
                undo.tap()
                XCTAssertTrue(undo.waitForNonExistence(timeout: 5))
                XCTAssertTrue(app.buttons.matching(NSPredicate(format:"label CONTAINS %@", "设计稿昨天就改完了。你们看，手机上这两个按钮")).firstMatch.exists)
                app.swipeDown()
                locate("speaker-1").tap()
                XCTAssertTrue(app.buttons["试听"].firstMatch.waitForExistence(timeout: 4))
                app.buttons["试听"].firstMatch.tap()
                try await shot("speaker-" + mode)
                app.buttons["完成"].firstMatch.tap()
            } else {
                app.segmentedControls.buttons[en ? "Transcript" : "原文"].firstMatch.tap()
                locate("speaker-1").tap()
                let done = app.buttons[en ? "Done" : "完成"].firstMatch
                XCTAssertTrue(done.waitForExistence(timeout: 4))
                try await shot("speaker-" + mode)
                done.tap()
            }
            let line = app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "人齐了")).firstMatch
            XCTAssertTrue(app.buttons[en ? "Done" : "完成"].firstMatch.waitForNonExistence(timeout: 5))
            if !line.isHittable { app.swipeUp(velocity: .slow) }
            XCTAssertTrue(line.isHittable)
            if pad || mode == "largest-type" {
                print("Transcript edit target", line.frame, "window", app.frame, "slider", app.sliders.firstMatch.frame)
                try await shot("edit-location-" + mode)
            }
            if pad {
                line.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.72)).press(forDuration: 1)
            } else {
                // At accessibility sizes only the top half of this turn may be visible.
                line.press(forDuration: 1)
            }
            let edit = app.buttons[en ? "Edit paragraph" : "修改本段"].firstMatch
            XCTAssertTrue(edit.waitForExistence(timeout: 4))
            edit.tap()
            XCTAssertTrue(locate("part-0").waitForExistence(timeout: 4))
            try await shot("edit-" + mode)
        }
    }

    func testInsights() async throws {
        device.appearance = .light
        if pad { device.orientation = .landscapeLeft }
        defer { device.orientation = .portrait }
        for mode in featureModes {
            let en = mode == "english"
            recording(mode)
            let more = app.buttons[en ? "More" : "更多"].firstMatch
            more.tap()
            if mode == "light" || pad { try await shot("export-menu") }
            app.buttons[en ? "Insights" : "洞察"].firstMatch.tap()
            let kind = locate("insight-critique")
            XCTAssertTrue(kind.waitForExistence(timeout: 4))
            if mode == "light" || pad {
                try await shot("insights-empty")
                kind.tap()
                XCTAssertTrue(app.alerts.buttons["生成"].waitForExistence(timeout: 4))
                try await shot("insights-consent")
                app.alerts.buttons["生成"].tap()
            }
            let ref = locate("citation-L4")
            XCTAssertTrue(ref.waitForExistence(timeout: 6))
            try await shot("insights-" + mode)
            if mode == "light" || pad {
                kind.tap()
                XCTAssertTrue(app.alerts.staticTexts["再生成一份「点评」？"].firstMatch.waitForExistence(timeout: 4))
                app.alerts.buttons["取消"].tap()
                ref.coordinate(withNormalizedOffset: CGVector(dx: 0.86, dy: 0.5)).tap()
                XCTAssertTrue(app.sliders.firstMatch.waitForExistence(timeout: 4))
                XCTAssertNotEqual(app.sliders.firstMatch.value as? String, "00:00")
                try await shot("insights-jump")
            }
        }
    }

    func testVoices() async throws {
        device.appearance = .light
        if pad { device.orientation = .landscapeLeft }
        defer { device.orientation = .portrait }
        feature("empty", args: ["-empty"])
        tab("声纹")
        XCTAssertTrue(app.staticTexts["暂无声纹"].firstMatch.waitForExistence(timeout: 5))
        XCTAssertFalse(locate("add-voice").isEnabled)
        try await shot("voices-empty")
        for mode in featureModes {
            let en = mode == "english"
            feature(mode, args: ["-voices", "-voice-engine"])
            tab(en ? "Voices" : "声纹")
            let add = locate("add-voice")
            XCTAssertTrue(add.waitForExistence(timeout: 5))
            if mode == "light" || pad {
                for index in [1, 2] {
                    add.tap()
                    let row = app.buttons["合成会议"].firstMatch
                    XCTAssertTrue(row.waitForExistence(timeout: 4))
                    XCTAssertFalse(app.buttons["官网上线周会"].exists)
                    row.tap(); locate("enroll-" + String(index)).tap()
                    app.buttons["录入"].firstMatch.tap()
                    XCTAssertTrue(app.alerts.buttons["录入"].waitForExistence(timeout: 4))
                    if index == 1 {
                        try await shot("voices-consent")
                        app.alerts.buttons["取消"].tap()
                        app.buttons["录入"].firstMatch.tap()
                    }
                    app.alerts.buttons["录入"].tap()
                    XCTAssertTrue(locate(index == 1 ? "sample-嘉慧" : "sample-浩然").waitForExistence(timeout: 9))
                }
                locate("sample-嘉慧").tap()
                try await shot("voices-listen")
                locate("voice-嘉慧").tap()
                app.buttons["删除声纹…"].firstMatch.tap()
                app.alerts.buttons["删除"].tap()
                let undo = app.buttons["撤销"].firstMatch
                XCTAssertTrue(undo.waitForExistence(timeout: 6))
                try await shot("voices-undo")
                undo.tap()
            }
            XCTAssertTrue(locate("sample-嘉慧").waitForExistence(timeout: 5))
            try await shot("voices-" + mode)
        }
    }
}

extension Screens {
    func testVocabularyPaste() async throws {
        device.appearance = .light
        if pad { device.orientation = .landscapeLeft }
        defer { device.orientation = .portrait }
        openPages(["-empty"])
        app.buttons["设置"].firstMatch.tap()
        app.staticTexts["词表"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["暂无词条"].firstMatch.waitForExistence(timeout: 5))
        app.buttons["粘贴导入"].firstMatch.tap()
        let input = app.textViews.firstMatch
        XCTAssertTrue(input.waitForExistence(timeout: 5))
        input.tap()
        input.typeText("Blueboat = Blueboad\nLeafboat = Leafboad")
        let confirm = app.buttons["导入 2 个"].firstMatch
        XCTAssertTrue(confirm.waitForExistence(timeout: 5))
        try await shot("vocabulary-import")
        confirm.tap()
        let undo = app.buttons["撤销"].firstMatch
        XCTAssertTrue(undo.waitForExistence(timeout: 5))
        XCTAssertFalse(app.staticTexts["暂无词条"].firstMatch.exists)
        try await shot("vocabulary-undo")
        undo.tap()
        XCTAssertTrue(app.staticTexts["暂无词条"].firstMatch.waitForExistence(timeout: 5))
    }

    func testOfflineModels() async throws {
        continueAfterFailure = false
        device.appearance = .light
        if pad { device.orientation = .landscapeLeft }
        defer { device.orientation = .portrait }
        openPages(["-empty", "-offline"])
        app.buttons["设置"].firstMatch.tap()
        locate("model-settings").tap()
        XCTAssertTrue(locate("offline-models").waitForExistence(timeout: 6))
        locate("offline-models").tap()
        let wifi = app.switches.firstMatch
        XCTAssertTrue(wifi.waitForExistence(timeout: 5))
        XCTAssertEqual(wifi.value as? String, "1")
        try await shot("model-downloads")
        for name in ["recognition", "separation", "voice"] {
            let button = locate("download-" + name)
            if !button.exists { app.swipeUp(velocity: .slow) }
            XCTAssertTrue(button.waitForExistence(timeout: 4))
            XCTAssertTrue(button.isEnabled)
        }
    }

    func testFirstRun() async throws {
        continueAfterFailure = false
        for skip in [true, false] {
            app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN", skip ? "-skip-guide" : "-guide"]
            app.launch()
            XCTAssertTrue(locate("guide-add").waitForExistence(timeout: 7))
            XCTAssertTrue(app.staticTexts["导入示例录音？"].firstMatch.exists)
            XCTAssertEqual(locate("guide-add").label, "导入示例")
            XCTAssertEqual(locate("guide-skip").label, "暂不导入")
            XCTAssertFalse(app.staticTexts["官网上线周会"].firstMatch.exists)
            if !skip { try await shot("guide-question") }
            locate(skip ? "guide-skip" : "guide-add").tap()
            let finish = locate(skip ? "guide-done" : "guide-open")
            XCTAssertTrue(finish.waitForExistence(timeout: 6))
            try await shot(skip ? "guide-models" : "guide-sample")
            if skip {
                // Declining must persist even if the app restarts before finishing the tour.
                app.launch()
                XCTAssertTrue(app.staticTexts["暂无录音"].firstMatch.waitForExistence(timeout: 6))
                XCTAssertFalse(locate("guide-add").exists)
                XCTAssertFalse(app.staticTexts["官网上线周会"].firstMatch.exists)
                // Reopen guide from Settings -> General.
                app.buttons["设置"].firstMatch.tap()
                let general = app.staticTexts["通用"].firstMatch
                XCTAssertTrue(general.waitForExistence(timeout: 4))
                general.tap()
                let reopen = locate("restart-guide")
                XCTAssertTrue(reopen.waitForExistence(timeout: 4))
                reopen.tap()
                XCTAssertTrue(locate("guide-add").waitForExistence(timeout: 6))
                locate("guide-skip").tap()
                XCTAssertTrue(locate("guide-done").waitForExistence(timeout: 6))
                locate("guide-done").tap()
                XCTAssertTrue(app.staticTexts["暂无录音"].firstMatch.waitForExistence(timeout: 6))
            } else {
                finish.tap()
                XCTAssertTrue(app.sliders.firstMatch.waitForExistence(timeout: 6))
                XCTAssertTrue(app.staticTexts["示例录音无声"].firstMatch.exists)
                // Silent sample must not offer re-transcription or reprocessing.
                app.buttons["更多"].firstMatch.tap()
                XCTAssertTrue(app.buttons["改名"].firstMatch.waitForExistence(timeout: 4))
                XCTAssertFalse(app.buttons["重新处理"].exists)
                XCTAssertFalse(app.buttons["重新转写"].exists)
                // Relaunch: guide does not prompt again.
                app.launch()
                XCTAssertTrue(app.staticTexts["官网上线周会"].firstMatch.waitForExistence(timeout: 6))
                XCTAssertFalse(locate("guide-add").exists)
                XCTAssertTrue(app.staticTexts["示例录音无声"].firstMatch.exists)
                // Reopening guide from Settings reuses the existing sample without duplicating.
                app.buttons["设置"].firstMatch.tap()
                let general = app.staticTexts["通用"].firstMatch
                XCTAssertTrue(general.waitForExistence(timeout: 4))
                general.tap()
                let reopen = locate("restart-guide")
                XCTAssertTrue(reopen.waitForExistence(timeout: 4))
                reopen.tap()
                XCTAssertTrue(locate("guide-open").waitForExistence(timeout: 6))
                XCTAssertFalse(locate("guide-add").exists)
                locate("guide-done").tap()
                XCTAssertTrue(app.staticTexts["官网上线周会"].firstMatch.waitForExistence(timeout: 6))
                XCTAssertEqual(app.staticTexts.matching(NSPredicate(format: "label == %@", "官网上线周会")).count, 1)
            }
        }
    }

    func testSearchAndFolders() async throws {
        continueAfterFailure = false
        launch()
        locate("library-add").tap()
        app.buttons["管理文件夹"].firstMatch.tap()
        XCTAssertTrue(locate("folder-学习").waitForExistence(timeout: 4))
        try await shot("folders")
        locate("folder-学习").tap()
        app.buttons["移到"].firstMatch.tap()
        app.buttons["项目"].firstMatch.tap()
        XCTAssertTrue(locate("folder-项目/学习").waitForExistence(timeout: 6))
        app.launchArguments = ["-AppleLanguages", "(zh-Hans)", "-AppleLocale", "zh_CN", "-chat"]
        app.launch()
        let field = app.searchFields.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 7))
        field.tap()
        field.typeText("官网")
        XCTAssertTrue(locate("search-moment").waitForExistence(timeout: 6))
        try await shot("search")
        locate("ai-find").tap()
        XCTAssertTrue(app.staticTexts["Launch"].firstMatch.waitForExistence(timeout: 10))
        try await shot("ai-find")
        locate("search-moment").tap()
        XCTAssertTrue(app.sliders.firstMatch.waitForExistence(timeout: 6))
    }
}

extension Screens {
    private func models(_ args: [String], language: String = "zh-Hans", appearance: XCUIDevice.Appearance = .light) {
        continueAfterFailure = false
        device.appearance = appearance
        let region = language == "zh-Hant" ? "zh_TW" : language == "en" ? "en_US" : "zh_CN"
        let title = language == "zh-Hant" ? "設定" : language == "en" ? "Settings" : "设置"
        app.launchArguments = ["-AppleLanguages", "(" + language + ")", "-AppleLocale", region] + args
        app.launch()
        let settings = app.buttons[title].firstMatch
        XCTAssertTrue(settings.waitForExistence(timeout: 8))
        settings.tap()
        locate("model-settings").tap()
        if args.contains("UICTContentSizeCategoryAccessibilityXXXL") {
            // At XXXL dynamic type the lazy Form only creates rows down to the
            // first few transcription items until scrolled. Target the Models
            // Form itself (not the iPad split-view list behind the sheet).
            let modelsForm = app.collectionViews.containing(.button, identifier: "offline-models").firstMatch
            let form = modelsForm.waitForExistence(timeout: 3) ? modelsForm : app.collectionViews.element(boundBy: max(0, app.collectionViews.count - 1))
            XCTAssertTrue(form.waitForExistence(timeout: 5))
            for _ in 0..<2 where !locate("recognition-language").exists {
                form.swipeUp(velocity: .slow)
            }
        }
        XCTAssertTrue(locate("recognition-language").waitForExistence(timeout: 5))
    }

    func testLanguagePicker() async throws {
        if pad { device.orientation = .landscapeLeft }
        defer { device.orientation = .portrait }
        for language in ["en", "zh-Hant", "zh-Hans", "large"] {
            let large = language == "large"
            var args = ["-empty", "-offline", "-system-language"]
            if large { args += ["-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"] }
            models(args, language: large ? "zh-Hans" : language)
            if language == "zh-Hans" {
                XCTAssertTrue(app.staticTexts["当前按系统语言转写。下载转写模型后可自动检测语言。"].firstMatch.waitForExistence(timeout: 5))
                try await shot("models-system-language")
            }
            let picker = locate("recognition-language")
            if !picker.isHittable { app.swipeUp(velocity: .slow) }
            picker.tap()
            let automatic = language == "en" ? "Auto-detect" : language == "zh-Hant" ? "自動偵測" : "自动检测"
            let option = app.buttons[automatic].firstMatch
            XCTAssertTrue(option.waitForExistence(timeout: 4))
            XCTAssertTrue(option.isSelected)
            try await shot("recognition-language-" + language)
        }
        openPages(["-recording", "-preview", "-system-language"])
        XCTAssertTrue(app.buttons["show-recording"].firstMatch.waitForExistence(timeout: 5))
        app.buttons["show-recording"].firstMatch.tap()
        XCTAssertTrue(app.staticTexts["当前按系统语言转写。下载转写模型后可自动检测语言。"].waitForExistence(timeout: 5))
        try await shot("live-system-language")
    }

    func testServiceCatalog() async throws {
        if pad { device.orientation = .landscapeLeft }
        defer { device.orientation = .portrait }
        models(["-empty"])
        locate("add-chat").tap()
        XCTAssertTrue(locate("provider-openai").waitForExistence(timeout: 4))
        try await shot("chat-providers")
        locate("provider-openai").tap()
        XCTAssertTrue(locate("no-key").waitForExistence(timeout: 4))
        XCTAssertFalse(locate("fetch-models").isEnabled)
        XCTAssertFalse(app.buttons["选择模型"].exists)
        try await shot("models-no-key")
        for mode in ["denied", "empty", "available", "relay"] {
            models(["-catalog-" + mode])
            XCTAssertTrue(locate("chat-service").waitForExistence(timeout: 5))
            locate("chat-service").tap()
            let model = app.textFields["model"]
            XCTAssertTrue(model.waitForExistence(timeout: 4))
            XCTAssertEqual(model.value as? String, "test")
            if mode == "relay" {
                XCTAssertTrue(app.staticTexts["文字会转发至云端"].firstMatch.waitForExistence(timeout: 4))
                locate("change-provider").tap()
                XCTAssertTrue(locate("provider-custom").label.contains("文字会转发至云端"))
                try await shot("provider-relay")
                continue
            }
            let fetch = locate("fetch-models")
            XCTAssertTrue(fetch.waitForExistence(timeout: 4))
            fetch.tap()
            if mode == "available" {
                let choice = locate("choice-demo-other")
                XCTAssertTrue(choice.waitForExistence(timeout: 5))
                XCTAssertTrue(locate("choice-demo-new").exists)
                try await shot("models-api")
                app.buttons["取消"].firstMatch.tap()
                XCTAssertTrue(model.waitForExistence(timeout: 4))
                XCTAssertEqual(model.value as? String, "test")
                app.buttons["选择模型"].firstMatch.tap()
                choice.tap()
                XCTAssertEqual(model.value as? String, "demo-other")
            } else {
                let problem = locate("catalog-error")
                XCTAssertTrue(problem.waitForExistence(timeout: 5))
                XCTAssertEqual(problem.label, mode == "denied" ? "API Key 无效" : "模型列表为空")
                XCTAssertEqual(model.value as? String, "test")
                XCTAssertEqual(fetch.label, "重试")
                XCTAssertFalse(app.buttons["选择模型"].exists)
                try await shot("models-" + mode)
            }
        }
    }

    func testLanguageSupport() async throws {
        models(["-empty", "-language-form"])
        locate("recognition-language").tap()
        let language = app.buttons["粤语"].firstMatch
        XCTAssertTrue(language.waitForExistence(timeout: 5))
        language.tap()
        let add = locate("add-asr")
        XCTAssertTrue(add.waitForExistence(timeout: 5))
        add.tap()
        let manual = locate("provider-zhipu")
        XCTAssertTrue(manual.waitForExistence(timeout: 5))
        XCTAssertFalse(manual.label.contains("glm-"))
        try await shot("speech-providers")
        manual.tap()
        XCTAssertTrue(app.staticTexts["此服务仅支持自动检测"].waitForExistence(timeout: 5))
        XCTAssertTrue(app.staticTexts["此服务未提供模型列表"].exists)
        XCTAssertFalse(locate("fetch-models").exists)
        try await shot("models-manual")
        locate("change-provider").tap()
        locate("provider-openai").tap()
        let note = app.staticTexts["此服务不能指定粤语，将自动检测"]
        XCTAssertTrue(note.waitForExistence(timeout: 4))
        try await shot("models-unsupported-language")
        let field = app.textFields["model"]
        field.tap()
        field.typeText("gpt-transcribe")
        XCTAssertTrue(note.waitForNonExistence(timeout: 4))
        XCTAssertEqual(field.value as? String, "gpt-transcribe")
    }

    func testTinyASRSettingsAndPacks() async throws {
        continueAfterFailure = false
        if pad { device.orientation = .landscapeLeft }
        defer { device.orientation = .portrait }

        // 1. Settings -> Models -> Local transcription shows Lightweight (TinyASR), Qwen3-ASR, System, and Language Packs.
        for (tag, lang, dark, large) in [
            ("zh", "zh-Hans", false, false),
            ("zh-dark", "zh-Hans", true, false),
            ("hant", "zh-Hant", false, false),
            ("en", "en", false, false),
            ("large", "zh-Hans", false, true),
        ] {
            var args = ["-empty", "-offline"]
            if dark { args += ["-appearance", "dark"] }
            if large { args += ["-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"] }
            models(args, language: lang, appearance: dark ? .dark : .light)
            let offline = locate("offline-models")
            if !offline.exists || !offline.isHittable {
                let form = app.collectionViews.containing(.button, identifier: "recognition-language").firstMatch
                if form.exists { form.swipeDown(velocity: .slow) } else { app.collectionViews.firstMatch.swipeDown(velocity: .slow) }
            }
            XCTAssertTrue(offline.waitForExistence(timeout: 5))
            offline.tap()
            let packsLink = locate("tiny-packs")
            if !packsLink.waitForExistence(timeout: 4) { app.swipeUp(velocity: .slow) }
            XCTAssertTrue(packsLink.waitForExistence(timeout: 5))
            if !large {
                let sizeText = lang == "en" ? "About 37–46 MB" : lang == "zh-Hant" ? "約 37–46 MB" : "约 37–46 MB"
                let sizePred = NSPredicate(format: "label CONTAINS %@ OR value CONTAINS %@", sizeText, sizeText)
                XCTAssertTrue(app.staticTexts.matching(sizePred).firstMatch.waitForExistence(timeout: 3), "missing size text: " + sizeText)
                let unavailable = lang == "en" ? "System transcription is unavailable. Download a language pack."
                    : lang == "zh-Hant" ? "系統轉寫無法使用，請下載語言套件。"
                    : "系统转写不可用，请下载语言包。"
                XCTAssertTrue(app.staticTexts[unavailable].waitForExistence(timeout: 3), "missing unavailable footer: " + unavailable)
                XCTAssertFalse(app.staticTexts["未下载语言包时，系统转写可离线备用。"].exists)
            }
            try await shot("tiny-downloads-" + tag)
            packsLink.tap()
            let zhAction = locate("pack-action-zh.tzf.gz")
            XCTAssertTrue(zhAction.waitForExistence(timeout: 5))
            try await shot("tiny-packs-" + tag)
        }
        device.appearance = .light

        // 2. Cellular confirmation prompt before downloading.
        models(["-empty", "-offline", "-cellular"], language: "zh-Hans")
        locate("language-packs").tap()
        let dl = locate("pack-action-zh.tzf.gz")
        XCTAssertTrue(dl.waitForExistence(timeout: 5))
        dl.tap()
        XCTAssertTrue(app.alerts["使用流量下载？"].waitForExistence(timeout: 5))
        try await shot("tiny-cellular-prompt")
        app.alerts["使用流量下载？"].buttons["取消"].tap()

        // 3. Offline network error without hanging.
        models(["-empty", "-offline", "-offline-network"], language: "zh-Hans")
        locate("language-packs").tap()
        let dlOffline = locate("pack-action-zh.tzf.gz")
        XCTAssertTrue(dlOffline.waitForExistence(timeout: 5))
        dlOffline.tap()
        let err = locate("pack-error")
        XCTAssertTrue(err.waitForExistence(timeout: 5))
        XCTAssertTrue(err.label.contains("无法连接"))

        // 4. Live recording view offers clear language pack download entry when no packs are installed.
        openPages(["-recording", "-offline"])
        XCTAssertTrue(app.buttons["show-recording"].firstMatch.waitForExistence(timeout: 6))
        app.buttons["show-recording"].firstMatch.tap()
        let livePacks = locate("live-download-packs")
        XCTAssertTrue(livePacks.waitForExistence(timeout: 5))
        try await shot("tiny-live-download-entry")
    }
}
