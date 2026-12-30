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

@Composable fun PageTitle(title: String, back: () -> Unit) {
    Row(Modifier.fillMaxWidth().padding(4.dp), verticalAlignment = Alignment.CenterVertically) {
        Action(R.drawable.ic_arrowleft, tr("返回"), onClick = back)
        Text(title, Modifier.weight(1f), style = MaterialTheme.typography.titleMedium)
    }
}
@Composable fun Hint(text: String, warning: Boolean = false) {
    if (text.isNotBlank()) Text(text, style = MaterialTheme.typography.bodyMedium,
        color = if (warning) MaterialTheme.colorScheme.error else muted)
}
@Composable fun Option(label: String, detail: String = "", enabled: Boolean = true, action: () -> Unit) {
    Column(Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable(enabled = enabled, onClick = action)
        .padding(vertical = 10.dp), verticalArrangement = Arrangement.Center) {
        Text(label, color = if (enabled) ink else muted)
        Hint(detail)
    }
}
@Composable fun SectionTitle(label: String) {
    Text(label, Modifier.padding(top = 20.dp, bottom = 4.dp), style = MaterialTheme.typography.titleMedium)
}
@Composable fun Choose(label: String, current: String, options: List<Pair<String, String>>, select: (String) -> Unit) {
    var choosing by remember { mutableStateOf(false) }
    Row(Modifier.fillMaxWidth().heightIn(min = 52.dp).clickable { choosing = true },
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(16.dp)) {
        Text(label, Modifier.weight(1f))
        Text(options.firstOrNull { it.first == current }?.second ?: current, Modifier.weight(1f), color = accent)
    }
    if (choosing) AlertDialog(onDismissRequest = { choosing = false }, title = { Text(label) }, text = {
        LazyColumn { items(options) { (key, name) ->
            Row(Modifier.fillMaxWidth().clickable { choosing = false; select(key) }.heightIn(min = 48.dp),
                verticalAlignment = Alignment.CenterVertically) {
                RadioButton(current == key, null); Spacer(Modifier.width(16.dp)); Text(name)
            }
        } }
    }, confirmButton = { TextButton({ choosing = false }) { Text(tr("取消")) } })
}

fun JSONObject.headline() = optString("title").ifBlank { tr("自定义") }
fun JSONObject.recipient(audio: Boolean): String {
    val host = optString("host")
    return when (optString("where")) {
        "here" -> tr("本机接口 · {0}", host)
        "invalid" -> tr("地址无效")
        "relay" -> if (audio) tr("录音会经 {0} 上传", host) else tr("原文和纪要会经 {0} 上传", host)
        else -> if (audio) tr("录音会上传至 {0}", host) else tr("原文和纪要会发送至 {0}", host)
    }
}
fun JSONObject.destinations(count: Int): String {
    val asr = getJSONObject("asr").getJSONObject("reach")
    val llm = getJSONObject("llm")
    val target = llm.optString("destinations").ifBlank { llm.optJSONObject("reach")?.optString("host").orEmpty() }
    return buildList {
        if (count > 0 && optBoolean("tinySelected")) add(tr("将在本机转写 {0} 条录音。", count))
        else if (count > 0) add(tr("将把 {0} 条录音发送至 {1} 转写。", count, asr.optString("host")))
        if (target.isNotEmpty()) add(if (llm.has("destinations")) tr("自动切换已开启，生成纪要时原文可能发送至 {0}。", target)
            else tr("转写后，原文将发送至 {0} 生成纪要。", target))
        if (asr.optBoolean("plain") || llm.optJSONObject("privacy")?.has("warning") == true) add(tr("连接未加密，同一网络中的其他人也可能看到。"))
    }.joinToString("\n")
}
private class EditService(val audio: Boolean, val original: JSONObject? = null)

@Composable fun SettingsPage(app: Notebook, config: JSONObject) {
    var page by rememberSaveable { mutableStateOf("") }
    if (page.isNotEmpty()) { Preferences(app, page, config) { page = "" }; return }
    var packs by rememberSaveable { mutableStateOf(false) }
    if (packs) { LanguagePacks(app, config) { packs = false }; return }
    val tiny = config.optBoolean("tinySelected")
    var editor by remember { mutableStateOf<EditService?>(null) }
    var device by remember { mutableStateOf(false) }
    var remove by remember { mutableStateOf<JSONObject?>(null) }
    var backup by remember { mutableStateOf(false) }
    var pending by remember { mutableStateOf<Pair<JSONObject, JSONArray>?>(null) }
    val asr = config.getJSONObject("asr")
    val services = config.rows("services")
    val voice = asr.optString("url").isNotBlank()
    val waiting = app.shelf?.optJSONArray("audioOnly") ?: JSONArray()
    fun change(method: String, vararg args: Pair<String, Any>) {
        app.attempt { call(method, *args); app.refresh() }
    }
    editor?.let { edit ->
        ModelEditor(app, config, edit.audio, edit.original) { editor = null }
        return
    }
    Column {
        PageTitle(tr("设置")) { app.settings = false }
        Column(Modifier.widthIn(max = 740.dp).fillMaxWidth().align(Alignment.CenterHorizontally)
            .verticalScroll(rememberScrollState()).padding(24.dp, 0.dp, 24.dp, 48.dp)) {
            SectionTitle(tr("转写@@标题"))
            if (voice) {
                Option(asr.headline(), asr.getString("model")) { editor = EditService(true, asr) }
                Destination(asr, true)
            } else Option(tr("选择服务"), if (tiny) tr("轻量") else tr("未设置转写服务")) { editor = EditService(true) }
            if (tiny) Option(tr("语言包"), if (config.optBoolean("tinyReady")) tr("已下载") else tr("下载语言包后可在本机转写")) { packs = true }
            Choose(tr("识别语言"), config.getString("language"), config.rows("languages").map {
                it.getString("id") to it.getString("name")
            }) { change("recordingLanguage", "value" to it) }
            if (voice || tiny) {
                Hint(config.getJSONObject("languageSupport").optString("note"))
                if (waiting.length() > 0 && (asr.has("consent") || config.optBoolean("tinyReady"))) TextButton({ pending = config to waiting }) {
                    Text(tr("处理 {0} 条录音", waiting.length()))
                }
                if (voice) TextButton({ remove = asr }) { Text(tr("移除转写服务")) }
            }
            SectionTitle(tr("大模型"))
            services.forEachIndexed { index, item ->
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.weight(1f)) {
                        Option(if (index == 0) tr("默认（{0}）", item.headline()) else item.headline(), item.getString("model")) {
                            editor = EditService(false, item)
                        }
                    }
                    Box {
                        var expanded by remember { mutableStateOf(false) }
                        val id = "id" to item.getString("id")
                        Action(R.drawable.ic_more, tr("更多")) { expanded = true }
                        DropdownMenu(expanded, { expanded = false }) {
                            if (index > 0) DropdownMenuItem({ Text(tr("设为默认")) }, { expanded = false; change("llmDefault", id) })
                            if (index > 1) DropdownMenuItem({ Text(tr("上移")) }, { expanded = false; change("llmMove", id, "index" to -1) })
                            if (index in 1 until services.lastIndex) DropdownMenuItem({ Text(tr("下移")) }, { expanded = false; change("llmMove", id, "index" to 1) })
                            DropdownMenuItem({ Text(tr("移除")) }, { expanded = false; remove = item })
                        }
                    }
                }
                Destination(item, false)
            }
            TextButton({ editor = EditService(false) }) { Text(tr("添加大模型")) }
            if (services.size > 1) {
                val list = listOf("" to tr("默认")) + services.map { it.getString("id") to it.headline() }
                for ((key, label) in listOf("notes" to tr("纪要"), "ask" to tr("问答"), "insight" to tr("洞察"))) {
                    Choose(label, config.optJSONObject("uses")?.optString(key).orEmpty(), list) { change("llmUse", "value" to key, "id" to it) }
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(tr("自动切换"), Modifier.weight(1f)); Switch(config.optBoolean("backup"), {
                        if (it) backup = true else change("llmBackup", "enabled" to false)
                    })
                }
            }
            Option(tr("词表")) { page = "words" }
            Option(tr("类型和标签")) { page = "kinds" }
            Option(tr("通用")) { page = "general" }
            Option(tr("关于")) { page = "about" }
            Option(tr("新手引导"), enabled = !app.take.active) {
                app.attempt {
                    val g = call("guide", "enabled" to true) as JSONObject
                    app.guideSample = g.optString("sample")
                    app.guide = true
                    app.settings = false
                }
            }
            Option(tr("系统设置")) { device = true }
        }
    }
    if (device) DeviceSettings(app) { device = false }
    if (backup) Prompt(tr("自动切换"), tr("服务不可用时依次改用其他服务，文字也会发送给它们。"), tr("开启"), { backup = false }) {
        backup = false; change("llmBackup", "enabled" to true)
    }
    remove?.let { service ->
        Prompt(tr("移除「{0}」？", service.headline()), tr("此服务的 API Key 将一并删除。"), tr("移除"), { remove = null }) {
            remove = null
            if (service.has("id")) change("llmDrop", "id" to service.getString("id"))
            else change("asrSave", "asr" to JSONObject(mapOf("provider" to "custom", "clear" to true)), "disableSystem" to true)
        }
    }
    pending?.let { (c, ids) ->
        Prompt(tr("处理录音"), c.destinations(ids.length()), tr("确定"), { pending = null }) {
            pending = null
            change("processAudio", "value" to (if (c.optBoolean("tinyReady")) "offline" else c.getJSONObject("asr").getString("consent")), "llm" to c.getJSONObject("llm"), "values" to ids)
        }
    }
}

@Composable private fun Destination(item: JSONObject, audio: Boolean) {
    val reach = item.optJSONObject("reach") ?: return
    Hint(if (item.optString("consent").isEmpty()) tr("待确认") else reach.recipient(audio))
    if (reach.optBoolean("plain")) Hint(tr("连接未加密"), true)
}
