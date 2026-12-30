package moe.kiwi.actaviva

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.*
import org.json.JSONArray
import org.json.JSONObject

import android.net.ConnectivityManager
import moe.kiwi.actaviva.core.Library

@Composable fun LanguagePacks(app: Notebook, config: JSONObject, back: () -> Unit) {
    BackHandler { back() }
    val scope = rememberCoroutineScope()
    var packs by remember { mutableStateOf(listOf<JSONObject>()) }
    var transfer by remember { mutableStateOf<Job?>(null) }
    var pending by remember { mutableStateOf<JSONObject?>(null) }
    var active by remember { mutableStateOf("") }
    var progress by remember { mutableFloatStateOf(0f) }
    var failure by remember { mutableStateOf("") }
    suspend fun refresh() {
        val data = call("tinyPacks", "locale" to app.locale.toLanguageTag()) as JSONArray
        packs = List(data.length()) { data.getJSONObject(it) }.sortedByDescending { it.optBoolean("Recommended") }
    }
    LaunchedEffect(Unit) { refresh() }
    fun change(p: JSONObject) {
        failure = ""; active = p.getString("File"); progress = 0f
        transfer = scope.launch {
            try {
                val args = JSONObject().put("value", active)
                if (p.optBoolean("Present")) Library.call("tinyDelete", args)
                else Library.call("tinyDownload", args) { progress = it.toFloat() }
            } catch (e: CancellationException) { throw e }
            catch (_: Exception) { failure = if (p.optBoolean("Present")) tr("无法删除语言包") else tr("下载失败") }
            finally {
                app.refresh(); active = ""; transfer = null
                scope.launch { refresh() }
            }
        }
    }
    fun size(p: JSONObject) = "${(p.getLong("Size") + 999999) / 1000000} MB"
    Column {
        PageTitle(tr("语言包"), back)
        LazyColumn(Modifier.widthIn(max = 740.dp).fillMaxWidth().align(Alignment.CenterHorizontally), contentPadding = PaddingValues(20.dp)) {
            item {
                Choose(tr("下载源"), config.optString("hub"), listOf("" to tr("自动"), "huggingface" to "Hugging Face", "mirror" to "hf-mirror.com")) {
                    app.attempt { call("modelHub", "value" to it); app.refresh() }
                }
                if (failure.isNotEmpty()) Hint(failure, true)
            }
            items(packs, key = { it.getString("File") }) { p ->
                val name = p.getString("Label")
                val present = p.getBoolean("Present")
                Row(Modifier.fillMaxWidth().padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text(if (p.getBoolean("Recommended")) tr("{0}（推荐）", name) else name)
                        Hint(size(p))
                    }
                    if (active == p.getString("File")) TextButton({ transfer?.cancel() }) { Text(tr("取消")) }
                    else TextButton({
                        if (present || app.getSystemService(ConnectivityManager::class.java).isActiveNetworkMetered) pending = p else change(p)
                    }, enabled = transfer == null) { Text(if (present) tr("删除") else tr("下载")) }
                }
                if (active == p.getString("File")) LinearProgressIndicator({ progress }, Modifier.fillMaxWidth())
            }
        }
    }
    pending?.let { p ->
        val delete = p.getBoolean("Present")
        Prompt(if (delete) tr("删除「{0}」语言包？", p.getString("Label")) else tr("使用流量下载？"), size(p),
            if (delete) tr("删除") else tr("下载"), { pending = null }) { pending = null; change(p) }
    }
}
