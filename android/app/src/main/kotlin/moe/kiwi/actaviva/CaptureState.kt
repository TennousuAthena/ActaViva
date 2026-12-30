package moe.kiwi.actaviva

// Single writer. Join the previous read loop before a manual transition.
internal class CaptureState {
    enum class Mode { Waiting, Recording, Interrupted, Paused, Finished, Failed }
    var mode = Mode.Waiting
        private set
    var frames = 0L
        private set
    private var generation = 0L
    private val active get() = mode == Mode.Waiting || mode == Mode.Recording || mode == Mode.Interrupted

    fun silence(muted: Boolean) {
        if (!active) return
        val next = if (muted) Mode.Interrupted else Mode.Recording
        if (mode != next) { mode = next; generation++ }
    }
    fun pause() { if (active) { mode = Mode.Paused; generation++ } }
    fun resume() { if (mode == Mode.Paused) mode = Mode.Waiting }
    fun stop() { if (mode != Mode.Failed) mode = Mode.Finished }
    fun fail() { if (active) mode = Mode.Failed }
    fun beginRead() = generation

    // Discard a block spanning either edge of a mute, even a rapid mute/unmute.
    fun accept(start: Long, bytes: Int, write: () -> Unit): Boolean {
        if (bytes <= 0 || bytes % 2 != 0) { fail(); return false }
        if (mode != Mode.Recording || start != generation) return false
        try { write() } catch (e: Exception) { fail(); throw e }
        frames += bytes / 2
        return true
    }
}
