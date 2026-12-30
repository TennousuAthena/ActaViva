package moe.kiwi.actaviva

/** Tracks the active caption session so late poll or flush results never write into a finished or new recording. */
class CaptionState {
    private var session = 0L
    private var active = false
    private var stopping = false
    var text: String = ""
        private set

    fun start(): Long {
        session += 1
        active = true
        stopping = false
        text = ""
        return session
    }

    fun append(token: Long, chunk: String): String? {
        if (token != session || !active) return null
        val cleaned = chunk.trim()
        if (cleaned.isEmpty()) return null
        text = (text + "\n" + cleaned).trim().takeLast(600)
        return text
    }

    fun notice(token: Long, message: String): String? {
        if (token != session || !active || stopping) return null
        text = message
        return text
    }

    fun beginStop(token: Long) {
        if (token == session) stopping = true
    }

    fun finish(token: Long) {
        if (token == session) {
            active = false
            stopping = false
        }
    }
}
