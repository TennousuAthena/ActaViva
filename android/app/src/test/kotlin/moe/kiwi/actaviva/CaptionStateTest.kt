package moe.kiwi.actaviva

import org.junit.Assert.*
import org.junit.Test

class CaptionStateTest {
    @Test fun appendsDuringCaptureAndStopFlush() {
        val state = CaptionState()
        val token = state.start()
        assertEquals("第一句", state.append(token, "第一句"))
        state.beginStop(token)
        assertEquals("第一句\n最后一句", state.append(token, "  最后一句  "))
        assertNull(state.notice(token, "字幕已暂停，录音继续。"))
        state.finish(token)
        assertNull(state.append(token, "结束后迟到的文字"))
        assertEquals("第一句\n最后一句", state.text)
    }

    @Test fun ignoresStaleTokenAfterNewRecordingStarts() {
        val state = CaptionState()
        val first = state.start()
        assertEquals("旧录音", state.append(first, "旧录音"))
        val second = state.start()
        assertEquals("", state.text)
        assertNull(state.append(first, "旧录音尾句"))
        assertNull(state.notice(first, "字幕已暂停，录音继续。"))
        state.finish(first)
        assertEquals("新录音", state.append(second, "新录音"))
    }
}
