package moe.kiwi.actaviva.core

import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CancellableContinuation
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import org.json.JSONObject

/**
 * The recording library (Go, cmd/mobile) in the app's process. Its state is
 * global, so there is one. Calls are answered in any order; changes run in the
 * order they were made. Cancelling the coroutine stops the call.
 */
object Library {
    class Failure(message: String) : Exception(message)

    /**
     * What only the system can do for the library: sound files, speech models,
     * the key store. Throw a [Failure] with a code of internal/mobile/host.go.
     */
    fun interface Host { suspend fun answer(name: String, args: JSONObject, progress: (Double) -> Unit): Any }

    private class Call(val reply: CancellableContinuation<Any>, val progress: ((Double) -> Unit)?)

    private val calls = ConcurrentHashMap<Long, Call>()
    private val asked = ConcurrentHashMap<Long, Job>()
    private val lastID = AtomicLong()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    @Volatile private var isOpen = false
    @Volatile private var host: Host? = null
    @Volatile private var changed: (name: String, id: String) -> Unit = { _, _ -> }

    init { System.loadLibrary("actaviva_session") }

    /** Opens the library with the fields of internal/mobile.Options. */
    suspend fun open(options: JSONObject, host: Host? = null, changed: (name: String, id: String) -> Unit = { _, _ -> }) = withContext(Dispatchers.IO) {
        this@Library.host = host
        this@Library.changed = changed
        nativeOpen(options.toString().toByteArray())?.let { throw Failure(String(it)) }
        isOpen = true
    }

    /** Stops what runs and closes the library. The queue goes on next time. */
    suspend fun close() = withContext(Dispatchers.IO) { nativeClose(); isOpen = false }

    /** Answers with a JSONObject, JSONArray, String, Number or Boolean. */
    suspend fun call(method: String, args: JSONObject = JSONObject(), progress: ((Double) -> Unit)? = null): Any =
        suspendCancellableCoroutine { reply ->
            if (!isOpen) { reply.cancel(); return@suspendCancellableCoroutine }
            val id = lastID.incrementAndGet()
            calls[id] = Call(reply, progress)
            nativeCall(id, method.toByteArray(), args.toString().toByteArray())
            reply.invokeOnCancellation { nativeCancel(id) }
        }

    /** Called from Go's threads. The kinds are those of internal/mobile/session.go. */
    @JvmStatic
    private fun hear(kind: Int, id: Long, data: ByteArray) {
        val text = String(data)
        when (kind) {
            1 -> calls.remove(id)?.reply?.let { reply ->
                val answer = JSONObject(text)
                val error = answer.optString("error")
                reply.resumeWith(if (error.isEmpty()) Result.success(answer.get("data")) else Result.failure(Failure(error)))
            }
            2 -> calls[id]?.progress?.invoke(text.toDouble())
            3 -> JSONObject(text).let { changed(it.getString("name"), it.getString("id")) }
            4 -> {
                val job = scope.launch(start = CoroutineStart.LAZY) { answer(id, JSONObject(text)) }
                asked[id] = job
                job.invokeOnCompletion { asked.remove(id) }
                job.start()
            }
            5 -> asked[id]?.cancel()
        }
    }

    private suspend fun answer(id: Long, question: JSONObject) {
        val reply = JSONObject()
        try {
            val host = host ?: throw Failure("unsupported")
            reply.put("data", JSONObject.wrap(host.answer(question.getString("name"), question.getJSONObject("args")) { nativeAdvance(id, it) }))
        } catch (e: CancellationException) {
            reply.put("error", "cancelled")
        } catch (e: Exception) {
            reply.put("error", e.message ?: e.javaClass.simpleName)
        }
        nativeAnswer(id, reply.toString().toByteArray())
    }

    @JvmStatic private external fun nativeOpen(options: ByteArray): ByteArray?
    @JvmStatic private external fun nativeClose()
    @JvmStatic private external fun nativeCall(id: Long, method: ByteArray, args: ByteArray)
    @JvmStatic private external fun nativeCancel(id: Long)
    @JvmStatic private external fun nativeAnswer(id: Long, data: ByteArray)
    @JvmStatic private external fun nativeAdvance(id: Long, done: Double)
}
