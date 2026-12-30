package moe.kiwi.actaviva

import org.junit.Assert.*
import org.junit.Test
import moe.kiwi.actaviva.CaptureState.Mode

class CaptureStateTest {
    private val state = CaptureState()
    private var written = 0L
    private fun read(n: Int = 3200, during: () -> Unit = {}): Boolean {
        val before = state.beginRead()
        during()
        val saved = state.accept(before, n) { written += n }
        assertEquals(written, state.frames * 2)
        return saved
    }
    @Test fun initiallyMuted() {
        assertFalse(read()); state.silence(true); repeat(10) { assertFalse(read()) }
        assertEquals(0L, written); state.silence(false); assertTrue(read())
    }
    @Test fun eitherEdgeDropsTheMixedBlock() {
        state.silence(false); assertTrue(read())
        assertFalse(read { state.silence(true) }); assertFalse(read())
        assertFalse(read { state.silence(false) }); assertTrue(read()); assertEquals(3200L, state.frames)
    }
    @Test fun pauseWhileMuted() {
        state.silence(true); state.pause(); state.silence(false); assertFalse(read())
        assertEquals(Mode.Paused, state.mode); state.resume(); assertFalse(read())
        state.silence(false); assertTrue(read())
    }
    @Test fun stopWhileMuted() {
        state.silence(false); read(); state.silence(true); state.stop(); state.silence(false)
        state.resume(); assertFalse(read()); assertEquals(Mode.Finished, state.mode)
    }
    @Test fun rapidChanges() {
        state.silence(false)
        repeat(100) {
            assertFalse(read { state.silence(true); state.silence(false) })
            assertTrue(read { state.silence(false) })
        }
        assertEquals(160000L, state.frames)
    }
    @Test fun readError() {
        state.silence(false); read(); assertFalse(read(-6)); state.silence(false)
        assertEquals(Mode.Failed, state.mode); assertFalse(read()); assertEquals(1600L, state.frames)
    }
    @Test fun writeError() {
        state.silence(false)
        assertThrows(java.io.IOException::class.java) { state.accept(state.beginRead(), 32) { throw java.io.IOException() } }
        assertEquals(Mode.Failed, state.mode); assertEquals(0L, state.frames)
    }
}
