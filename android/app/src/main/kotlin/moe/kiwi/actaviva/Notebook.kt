package moe.kiwi.actaviva

import android.app.Application
import android.content.Context
import android.content.Intent
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyInfo
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import androidx.compose.runtime.*
import java.io.File
import java.security.KeyStore
import java.util.TimeZone
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.SecretKeyFactory
import javax.crypto.spec.GCMParameterSpec
import kotlinx.coroutines.*
import moe.kiwi.actaviva.core.Library
import org.json.JSONObject

private var translations = emptyMap<String, String>()
private val plural = Regex("""\{(\d+)\|([^{}|]*)\|([^{}|]*)\}""")
fun tr(key: String, vararg args: Any): String {
    var text = plural.replace(translations.getValue(key)) { match ->
        val (index, one, many) = match.destructured
        if (args[index.toInt()].toString() == "1") one else many
    }
    args.forEachIndexed { i, value -> text = text.replace("{$i}", value.toString()) }
    return text
}

fun JSONObject.rows(key: String): List<JSONObject> {
    val array = optJSONArray(key) ?: return emptyList()
    return List(array.length()) { array.getJSONObject(it) }
}

suspend fun call(method: String, vararg fields: Pair<String, Any>) =
    Library.call(method, JSONObject(mapOf(*fields)))

class Notebook : Application() {
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    val locale by lazy { Platform.locale(this) }
    val home get() = File(noBackupFilesDir, "library")
    var shelf by mutableStateOf<JSONObject?>(null)
    var detail by mutableStateOf<JSONObject?>(null)
    var importing by mutableStateOf(false)
    var guide by mutableStateOf(false)
    var guideSample by mutableStateOf("")
    var online by mutableStateOf(false)
    val questions = Conversation()
    var single by mutableStateOf<Conversation?>(null)
    private val ui by lazy { getSharedPreferences("display", MODE_PRIVATE) }
    var theme by mutableStateOf("")
    fun appearance(choice: String) { theme = choice; ui.edit().putString("theme", choice).apply() }
    var settings by mutableStateOf(false)
    var query by mutableStateOf("")
    var error by mutableStateOf<String?>(null)
    var captions by mutableStateOf("")
    var showCapture by mutableStateOf(false)
    var take by mutableStateOf(Take())
    var position by mutableFloatStateOf(0f)
    var playing by mutableStateOf(false)
    val player by lazy { Playback(this) }
    private var lookup: Job? = null
    private var selected: Job? = null
    private var changed: Job? = null
    private var reload = false
    private var detailLookup: Job? = null
    var visible = false
    val requested = mutableSetOf<String>()
    val opened = CompletableDeferred<Unit>()

    override fun onCreate() {
        super.onCreate()
        theme = ui.getString("theme", "").orEmpty()
        val localized = createConfigurationContext(android.content.res.Configuration(resources.configuration).apply { setLocale(this@Notebook.locale) }).resources
        translations = localized.getStringArray(R.array.keys).zip(localized.getStringArray(R.array.texts)).toMap()
        attempt {
            val zone = TimeZone.getDefault()
            val secrets = Vault(this@Notebook)
            val keys = try { withContext(Dispatchers.IO) { secrets.load() } }
            catch (e: CancellationException) { throw e }
            catch (_: Exception) { throw Library.Failure(tr("无法读取已保存的密钥")) }
            val lang = when {
                locale.language != "zh" -> "en"
                locale.script == "Hant" || locale.country in listOf("HK", "TW", "MO") -> "zh-Hant"
                else -> "zh-Hans"
            }
            Library.open(JSONObject(mapOf("home" to home.path, "temp" to cacheDir.path,
                "locale" to lang, "zone" to zone.id, "utcOffset" to zone.rawOffset / 60000,
                "offers" to (listOf("secrets", "waveQueue", "waveCodec", "jobs", "progress") + if (Platform.simulated) listOf("loopbackOnly") else emptyList()), "secrets" to keys)), host = { name, args, _ ->
                if (name.startsWith("media.")) return@open withContext(Dispatchers.IO) {
                    try { convertAudio(name, args) }
                    catch (e: CancellationException) { throw e }
                    catch (_: Exception) { throw Library.Failure(if (name == "media.m4a") "write" else "unreadable") }
                }
                if (name != "secrets.save") throw Library.Failure("unsupported")
                withContext(Dispatchers.IO) { secrets.save(args.getJSONObject("secrets")) }
                true
            }) { name, id -> scope.launch {
                if (opened.isCompleted) {
                    if (name != "progress" && id == selectedId) reload = true
                    if (changed?.isActive != true) changed = launch {
                        delay(350)
                        refresh()
                        if (reload) { reload = false; reloadDetail() }
                    }
                }
            } }
            withContext(Dispatchers.IO) { File(home, "incoming.media").delete(); File(home, "incoming.wav").delete() }
            val initial = call("guide") as JSONObject
            guide = initial.getBoolean("show")
            guideSample = initial.optString("sample")
            val pending = (call("open") as JSONObject).getJSONArray("pending")
            for (i in 0 until pending.length()) {
                val dir = pending.getString(i)
                try { call("finish", "value" to dir) } catch (e: Library.Failure) {
                    if (File(dir).exists()) error = e.message
                }
            }
            opened.complete(Unit)
            monitorNetwork()
            refresh()
            Platform.onOpen(this@Notebook, keys)
        }.invokeOnCompletion { if (!opened.isCompleted) opened.cancel() }
    }

    fun attempt(action: suspend () -> Unit) = scope.launch {
        try { action() } catch (e: CancellationException) { throw e }
        catch (e: Exception) { error = (e as? Library.Failure)?.message ?: tr("操作失败") }
    }

    fun refresh(text: String = query) {
        query = text
        lookup?.cancel()
        lookup = attempt {
            if (text.isNotEmpty()) delay(180)
            val data = call("open", "value" to text) as JSONObject
            currentCoroutineContext().ensureActive()
            shelf = data
            Processing.plan(this@Notebook, call("jobPlan") as org.json.JSONArray)
        }
    }

    val selectedId get() = detail?.optJSONObject("item")?.optString("id")
    fun reloadDetail() {
        val id = selectedId ?: return
        detailLookup?.cancel()
        detailLookup = attempt {
            val fresh = call("detail", "id" to id) as JSONObject
            currentCoroutineContext().ensureActive()
            if (id == selectedId) detail = fresh
        }
    }

    fun select(id: String?, seconds: Double = 0.0) {
        detailLookup?.cancel()
        single?.task?.cancel()
        single = null
        selected?.cancel()
        player.close()
        detail = null
        if (id == null) return
        selected = attempt {
            val page = call("detail", "id" to id) as JSONObject
            val path = page.optString("audio")
            currentCoroutineContext().ensureActive()
            detail = page
            if (path.isNotEmpty()) player.prepare(path, seconds.toFloat())
        }
    }

    fun command(action: String) {
        if (action == Recorder.START) {
            if (take.active || !opened.isCompleted || opened.isCancelled) return
            player.pause()
            showCapture = true
            take = Take(Phase.Starting)
        }
        try {
            val intent = Intent(this, Recorder::class.java).setAction(action)
            if (action == Recorder.START) startForegroundService(intent) else startService(intent)
        } catch (_: Exception) {
            if (action == Recorder.START) take = Take()
            error = tr("无法开始录音")
        }
    }
}

// Only authenticated ciphertext goes in noBackupFilesDir. A missing or
// unreadable key must never be mistaken for an empty credential store.
class Vault(context: Context) {
    private val file = AtomicFile(File(context.noBackupFilesDir, "credentials"))
    private val alias = context.packageName + ".credentials"
    private fun key(create: Boolean): SecretKey {
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        val key = store.getKey(alias, null) as? SecretKey ?: run {
            check(create && !store.containsAlias(alias))
            KeyGenerator.getInstance("AES", "AndroidKeyStore").run {
                init(KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                    .setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                    .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build())
                generateKey()
            }
        }
        val info = SecretKeyFactory.getInstance("AES", "AndroidKeyStore").getKeySpec(key, KeyInfo::class.java) as KeyInfo
        @Suppress("DEPRECATION")
        check(Platform.simulated || info.isInsideSecureHardware)
        return key
    }

    fun load(): JSONObject {
        val bytes = try { file.readFully() } catch (e: java.io.FileNotFoundException) {
            if (file.baseFile.exists() || File(file.baseFile.path + ".bak").exists()) throw e
            return JSONObject()
        }
        require(bytes.size >= 28)
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.DECRYPT_MODE, key(false), GCMParameterSpec(128, bytes, 0, 12))
        return JSONObject(String(cipher.doFinal(bytes, 12, bytes.size - 12), Charsets.UTF_8))
    }

    fun save(keys: JSONObject) {
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, key(!file.baseFile.exists()))
        check(cipher.iv.size == 12)
        val bytes = cipher.iv + cipher.doFinal(keys.toString().toByteArray())
        val output = file.startWrite()
        try { output.write(bytes); file.finishWrite(output) }
        catch (e: Exception) { file.failWrite(output); throw e }
    }
}
