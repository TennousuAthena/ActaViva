package moe.kiwi.actaviva.load

import android.app.Activity
import android.os.Bundle
import android.util.Log
import moe.kiwi.actaviva.core.Library
import java.io.File
import java.util.TimeZone
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.launch
import org.json.JSONObject

/** Runs the shared library in a real app. `android/load/run.sh` opens it twice. */
class LoadActivity : Activity() {
    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        CoroutineScope(Dispatchers.Default).launch {
            try { check() } catch (e: Exception) { say("FAIL ${e.message}") }
        }
    }

    private fun say(line: String) { Log.i("ActaViva", "LOAD $line") }
    private suspend fun folders() = (Library.call("open") as JSONObject).getJSONArray("folders").length()

    private suspend fun check() {
        val home = File(filesDir, "library")
        // A file stands in for the key store. The key in it is made up.
        val keys = File(filesDir, "load-secrets.json")
        var saves = 0
        val zone = TimeZone.getDefault()
        Library.open(JSONObject(mapOf("home" to home.path, "temp" to cacheDir.path, "locale" to "zh-Hans", "zone" to zone.id,
            "utcOffset" to zone.rawOffset / 60000, "offers" to listOf("secrets"),
            "secrets" to if (keys.exists()) JSONObject(keys.readText()) else JSONObject())),
            host = { name, args, _ ->
                if (name != "secrets.save") throw Library.Failure("unsupported")
                keys.writeText(args.getJSONObject("secrets").toString())
                saves++
                true
            })
        val before = folders()
        say("PASS open in the app process, folders kept: $before")
        val started = System.currentTimeMillis()
        coroutineScope { List(400) { async { Library.call("open") } }.awaitAll() }
        say("PASS 400 overlapping calls, ms ${System.currentTimeMillis() - started}")
        Library.call("newFolder", JSONObject(mapOf("value" to "手机 📱 $started")))
        say((if (folders() == before + 1) "PASS" else "FAIL") + " write and read back")
        val service = JSONObject(mapOf("provider" to "custom", "url" to "https://one.invalid/v1", "model" to "demo", "key" to "fixture-value"))
        val notice = Library.call("modelNotice", JSONObject(mapOf("value" to "llm", "llm" to service))) as JSONObject
        service.put("consent", notice.getString("scope"))
        val config = Library.call("llmSave", JSONObject(mapOf("llm" to service))) as JSONObject
        val hidden = !File(home, "settings.json").readText().contains("fixture-value")
        say((if (config.getJSONObject("llm").getBoolean("saved") && saves == 1 && hidden) "PASS" else "FAIL") + " key given to the app, not the file")
        try { Library.call("checkUpdate"); say("PASS https request") } catch (e: Library.Failure) { say("NETWORK ${e.message}") }
        val stopped = CoroutineScope(Dispatchers.Default).async { Library.call("checkUpdate") }
        stopped.cancel()
        stopped.join()
        say((if (stopped.isCancelled) "PASS" else "FAIL") + " cancelled call")
        Library.close()
        say("DONE")
    }
}
