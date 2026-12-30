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

import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.ui.text.input.KeyboardType
import moe.kiwi.actaviva.core.Library

private fun JSONObject.disclosure(audio: Boolean) = listOfNotNull(
    recipient(audio),
    if (audio) tr("转写服务会收到整段录音。") else tr("生成纪要、问答和洞察时，模型会接收相关原文和纪要。"),
    when (optString("where")) {
        "device" -> tr("能管理该设备的人可以读取这些内容。")
        "here" -> if (audio) tr("如果它会转发到其他服务，录音也会上传，对方可以读取。") else tr("如果此服务转发文字，接收方也可以读取。")
        else -> tr("服务方可以读取这些内容。")
    },
    if (optBoolean("plain")) tr("连接未加密，同一网络中的其他人也可能看到。") else null
).joinToString("\n")

@Composable fun ModelEditor(app: Notebook, config: JSONObject, audio: Boolean, original: JSONObject?, back: () -> Unit) {
    var provider by remember { mutableStateOf(original) }
    val title = if (audio) tr("转写@@标题") else tr("大模型")
    BackHandler { back() }
    Column {
        PageTitle(title, back)
        Column(Modifier.widthIn(max = 740.dp).fillMaxWidth().align(Alignment.CenterHorizontally)
            .verticalScroll(rememberScrollState()).padding(24.dp, 0.dp, 24.dp, 40.dp)) {
            val selected = provider
            if (selected == null) {
                SectionTitle(tr("选择服务"))
                if (audio && config.optBoolean("tinyAvailable")) Option(tr("本机转写"), tr("轻量 · 推荐")) {
                    app.attempt { call("tinySelect"); app.refresh(); back() }
                }
                config.rows(if (audio) "asrPresets" else "presets").forEach { p ->
                    Option(p.headline(), if (p.getJSONObject("reach").optString("where") == "relay") tr("文字会转发至云端")
                        else p.optString("maker")) { provider = p }
                }
                Option(tr("自定义")) { provider = JSONObject().put("provider", "custom") }
            } else {
                Option(selected.headline(), tr("选择服务")) { provider = null }
                Connection(app, selected, original, audio, back)
            }
        }
    }
}

@Composable private fun Connection(app: Notebook, p: JSONObject, original: JSONObject?, audio: Boolean, back: () -> Unit) {
    val kind = if (audio) "asr" else "llm"
    val custom = p.optString("provider") == "custom"
    var url by remember { mutableStateOf(p.optString("url")) }
    var api by remember { mutableStateOf(p.optString("api")) }
    var model by remember { mutableStateOf(p.optString("model")) }
    var name by remember { mutableStateOf(p.optString("name")) }
    var saved by remember { mutableStateOf(p.optBoolean("saved")) }
    // Never save even a draft credential in an Activity state bundle.
    var key by remember { mutableStateOf("") }
    val draft = remember(url, api, model, key, saved, name) {
        JSONObject().put("provider", p.getString("provider")).put("url", url.trim()).put("model", model.trim())
            .put("api", api).put("name", name).put("effort", p.optString("effort")).put("saved", saved)
            .put("key", key.trim()).put("id", original?.optString("id").orEmpty())
    }
    var hints by remember(url, api, key, saved) { mutableStateOf<JSONObject?>(null) }
    var notice by remember(draft) { mutableStateOf<JSONObject?>(null) }
    var message by remember(draft) { mutableStateOf("") }
    var confirm by remember(draft) { mutableStateOf("") }
    var busy by remember { mutableStateOf<Job?>(null) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(draft) {
        hints = call("modelHints", "value" to kind, kind to draft) as JSONObject
        notice = call("modelNotice", "value" to kind, kind to draft) as JSONObject
    }
    val reach = notice?.getJSONObject("reach")
    val consent = notice?.optString("scope").orEmpty()
    val missing = hints?.optBoolean("needKey") == true && key.isBlank() && !saved
    val mismatch = !custom && (hints?.optJSONArray("guesses")?.length() ?: 0) > 0
    val manual = hints?.optBoolean("manualASR") == true
    val valid = consent.isNotEmpty() && model.isNotBlank() && !missing && !mismatch && busy == null
    var refresh by remember { mutableIntStateOf(0) }
    var choices by remember(url, api, key, saved) { mutableStateOf(listOf<String>()) }
    var failure by remember(url, api, key, saved) { mutableStateOf("") }
    var listing by remember(url, api, key, saved) { mutableStateOf(false) }
    var loading by remember { mutableStateOf(false) }
    val canList = hints != null && !missing && !mismatch && !manual && url.isNotBlank()
    LaunchedEffect(canList, refresh, url, api, key, saved) {
        if (!canList) return@LaunchedEffect
        delay(600)
        loading = true
        failure = ""
        try {
            val list = call(kind + "List", kind to draft) as JSONArray
            choices = List(list.length()) { list.getJSONObject(it).getString("id") }
            if (choices.isEmpty()) failure = tr("未找到模型")
        } catch (e: Library.Failure) { failure = e.message ?: tr("操作失败") }
        finally { loading = false }
    }
    fun submit(operation: String) {
        confirm = ""
        busy = scope.launch {
            try {
                val value = JSONObject(draft.toString()).put("consent", consent)
                call(kind + operation, kind to value, "disableSystem" to true)
                if (operation == "Save") { app.refresh(); back() } else message = tr("测试成功")
            } catch (e: Library.Failure) { message = e.message ?: tr("操作失败") }
            finally { busy = null }
        }
    }
    fun request(operation: String) {
        if (consent == original?.optString("consent")) submit(operation) else confirm = operation
    }
    val field = Modifier.fillMaxWidth().padding(vertical = 6.dp)
    if (custom) {
        if (!audio) OutlinedTextField(name, { name = it }, field, label = { Text(tr("名称")) }, singleLine = true)
        OutlinedTextField(url, { if (url != it) { key = ""; saved = false; model = "" }; url = it }, field,
            label = { Text(tr("地址")) }, singleLine = true, keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri))
        if (!audio) Choose(tr("接口格式"), api, listOf("" to "OpenAI", "anthropic" to "Anthropic")) { api = it }
    }
    OutlinedTextField(key, { key = it }, field, singleLine = true, label = { Text("API Key") },
        placeholder = { Text(if (saved) "••••••••" else tr("粘贴 API Key")) },
        visualTransformation = PasswordVisualTransformation(), keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password))
    if (saved) TextButton({ saved = false; key = "" }) { Text(tr("清除 API Key")) }
    if (missing) Hint(tr("请填写 API Key"))
    if (mismatch) Hint(tr("API Key 无效"), true)
    OutlinedTextField(model, { model = it }, field, singleLine = true, label = { Text(tr("输入模型名")) })
    if (manual) Hint(tr("此服务未提供模型列表"))
    if (loading) LinearProgressIndicator(Modifier.fillMaxWidth())
    Hint(failure, true)
    if (canList) Row {
        if (choices.isNotEmpty()) TextButton({ listing = true }) { Text(tr("选择模型")) }
        TextButton({ refresh++ }, enabled = !loading) { Text(if (failure.isEmpty()) tr("获取模型列表") else tr("重试")) }
    }
    if (listing) {
        var query by remember { mutableStateOf("") }
        AlertDialog(onDismissRequest = { listing = false }, title = { Text(tr("选择模型")) }, text = {
            Column {
                OutlinedTextField(query, { query = it }, singleLine = true, label = { Text(tr("搜索")) })
                LazyColumn { items(choices.filter { it.contains(query, true) }) { item -> Option(item) { model = item; listing = false } } }
            }
        }, confirmButton = { TextButton({ listing = false }) { Text(tr("取消")) } })
    }
    Hint(hints?.optJSONObject("languageSupport")?.optString("note").orEmpty())
    if (reach != null && url.isNotBlank()) {
        Hint(reach.recipient(audio))
        if (reach.optBoolean("plain")) Hint(tr("连接未加密，同一网络中的其他人也可能看到。"), true)
        if (confirm.isNotEmpty()) Prompt(tr("使用范围"), reach.disclosure(audio), tr("同意"), { confirm = "" }) { submit(confirm) }
    }
    Hint(message, message != tr("测试成功"))
    Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        if (busy != null) TextButton({ busy?.cancel() }) { Text(tr("停止")) }
        else {
            TextButton({ request("Test") }, enabled = valid) { Text(tr("测试")) }
            Button({ request("Save") }, enabled = valid) { Text(tr("保存")) }
        }
    }
}
