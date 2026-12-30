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
import androidx.compose.ui.text.*
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.ui.text.input.ImeAction
import moe.kiwi.actaviva.core.Library

class Exchange(val question: String) {
    var response by mutableStateOf<JSONObject?>(null)
    var error by mutableStateOf("")
}

class Conversation(val id: String? = null) {
    var text by mutableStateOf("")
    var task by mutableStateOf<Job?>(null)
    val exchanges = mutableStateListOf<Exchange>()
    fun send(app: Notebook, retry: Boolean = false) {
        if (task != null) return
        val question = if (retry) exchanges.removeAt(exchanges.lastIndex).question else text.trim()
        if (question.isEmpty()) return
        if (!retry) text = ""
        val history = JSONArray()
        for (entry in exchanges.takeLast(3)) entry.response?.let {
            history.put(JSONObject().put("role", "user").put("text", entry.question))
            history.put(JSONObject().put("role", "assistant").put("text", it.getString("answer")))
        }
        val turn = Exchange(question)
        exchanges.add(turn)
        task = app.scope.launch(start = CoroutineStart.LAZY) {
            try {
                val response = call(if (id == null) "askLibrary" else "ask", "id" to id.orEmpty(), "value" to question, "history" to history, "was" to app.shelf!!.getJSONObject("config").getJSONObject("ask").optString("consent")) as JSONObject
                ensureActive()
                if (response.optString("answer").isBlank()) throw Library.Failure(tr("未收到回答"))
                turn.response = response
            } catch (_: CancellationException) { turn.error = tr("已停止") }
            catch (e: Exception) { turn.error = (e as? Library.Failure)?.message ?: tr("操作失败") }
            finally { task = null }
        }
        task?.start()
    }
}

@Composable fun Questions(app: Notebook, shelf: JSONObject, chat: Conversation) {
    val service = shelf.getJSONObject("config").getJSONObject("ask")
    val single = chat.id != null
    fun close() { chat.task?.cancel(); app.single = null }
    BackHandler(single) { close() }
    Column(Modifier.fillMaxSize().padding(bottom = if (!single && !app.take.active) 76.dp else 0.dp)) {
        if (single) PageTitle(app.detail?.getJSONObject("item")?.getString("title").orEmpty()) { close() }
        else Text(tr("问答"), Modifier.padding(24.dp, 16.dp), style = MaterialTheme.typography.headlineLarge)
        if (shelf.optInt("total") == 0) { Empty(tr("暂无录音"), R.drawable.ic_chatrounddots); return@Column }
        if (!service.has("consent")) {
            Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
                Hint(if (service.has("id")) tr("待确认") else tr("未设置大模型"))
                Button({ app.settings = true }) { Text(tr("前往设置")) }
            }
            return@Column
        }
        val list = rememberLazyListState()
        LaunchedEffect(chat.exchanges.size) { if (chat.exchanges.isNotEmpty()) list.scrollToItem(chat.exchanges.lastIndex) }
        LazyColumn(Modifier.weight(1f).fillMaxWidth(), state = list, contentPadding = PaddingValues(24.dp, 8.dp), verticalArrangement = Arrangement.spacedBy(20.dp)) {
            if (chat.exchanges.isEmpty()) {
                val examples = if (single) listOf(app.detail!!.getJSONObject("item").getString("title")) else shelf.strings("samples")
                items(examples) { title ->
                    val question = tr("「{0}」有哪些要点？", title)
                    Option(question) { chat.text = question }
                }
            }
            itemsIndexed(chat.exchanges) { index, turn ->
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text(turn.question, fontWeight = FontWeight.SemiBold)
                    if (turn.error.isNotBlank()) {
                        Hint(turn.error, true)
                        if (index == chat.exchanges.lastIndex) TextButton({ chat.send(app, true) }) { Text(tr("重试")) }
                    } else if (turn.response == null) Hint(tr("正在查找"))
                    turn.response?.let { response -> Answer(response) { ref ->
                        val id = chat.id ?: ref.optString("rec_id")
                        if (id.isNotEmpty()) {
                            if (single) close()
                            app.select(id, ref.optDouble("t", 0.0))
                        }
                    } }
                }
            }
        }
        Column(Modifier.padding(horizontal = 20.dp, vertical = 4.dp)) {
            if (single) Hint(tr("仅限这条录音"))
            service.optJSONObject("privacy")?.let { Hint(it.optString("text")); Hint(it.optString("warning"), true) }
            Row(verticalAlignment = Alignment.CenterVertically) {
                OutlinedTextField(chat.text, { chat.text = it }, Modifier.weight(1f), label = { Text(tr("提问")) }, maxLines = 3,
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send), keyboardActions = KeyboardActions(onSend = { chat.send(app) }))
                if (chat.task != null) TextButton({ chat.task?.cancel() }) { Text(tr("停止")) }
                else TextButton({ chat.send(app) }, enabled = chat.text.isNotBlank()) { Text(tr("发送")) }
            }
        }
    }
}

// Only the core's resolved citation tokens can navigate. No URL, HTML or
// image from the model is interpreted as an action.
private val inline = Regex("""\[\[cite:([RL0-9:]+)\]\]|\*\*(.+?)\*\*|`([^`]+)`""")
@Composable fun Answer(answer: JSONObject, locate: (JSONObject) -> Unit) {
    val refs = answer.optJSONObject("refs")
    val color = accent
    var previous = ""
    for (raw in answer.getString("answer").lineSequence().filter { it.isNotBlank() }) {
        val heading = raw.startsWith('#')
        val line = raw.trimStart('#', ' ').replace(Regex("^[*-] "), "•  ")
        val content = buildAnnotatedString {
            var end = 0
            for (match in inline.findAll(line)) {
                append(line.substring(end, match.range.first))
                val (key, bold, code) = match.destructured
                when {
                    bold.isNotEmpty() -> withStyle(SpanStyle(fontWeight = FontWeight.SemiBold)) { append(bold) }
                    code.isNotEmpty() -> withStyle(SpanStyle(fontFamily = FontFamily.Monospace)) { append(code) }
                    else -> refs?.optJSONObject(key)?.let { ref ->
                        val date = ref.optString("recorded_at").take(10)
                        val id = ref.optString("rec_id")
                        val time = clock(ref.optDouble("t", 0.0).toInt())
                        val label = if (date.isNotEmpty() && previous != id) date + "  " + time else time
                        previous = id
                        withLink(LinkAnnotation.Clickable(key, TextLinkStyles(SpanStyle(color = color))) { locate(ref) }) { append("  $label  ") }
                    }
                }
                end = match.range.last + 1
            }
            append(line.substring(end))
        }
        Text(content, style = if (heading) MaterialTheme.typography.titleMedium else MaterialTheme.typography.bodyLarge)
    }
}
