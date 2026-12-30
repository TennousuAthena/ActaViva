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

fun JSONObject.strings(name: String): List<String> {
    val values = optJSONArray(name) ?: return emptyList()
    return List(values.length()) { values.getString(it) }
}

@Composable fun Secondary(app: Notebook, shelf: JSONObject, tab: Int, title: String, icon: Int) {
    if (tab == 2) { Questions(app, shelf, app.questions); return }
    Column(Modifier.fillMaxSize().padding(horizontal = 24.dp)) {
        Text(title, Modifier.padding(vertical = 12.dp), style = MaterialTheme.typography.headlineLarge)
        if (tab == 1) Todos(app, shelf, icon) else Voices(app, icon)
    }
}

@Composable private fun Todos(app: Notebook, shelf: JSONObject, icon: Int) {
    val rows = shelf.rows("todos")
    val me = shelf.getJSONObject("config").optString("owner")
    var owner by rememberSaveable { mutableStateOf<String?>(me) }
    var status by rememberSaveable { mutableStateOf("open") }
    var undo by remember { mutableStateOf<JSONObject?>(null) }
    fun change(row: JSONObject, state: String) {
        app.attempt {
            call("todo", "index" to row.getLong("id"), "value" to state)
            undo = row.takeIf { state == "dismissed" }
            app.refresh()
        }
    }
    val owners = (listOf(me) + rows.flatMap { it.strings("owners") }).distinct()
    val groups = rows.filter { (status == "" || it.optString("status") == status) && (owner == null || owner in it.strings("owners")) }
        .groupBy { it.getString("rec_id") }
    Choose(tr("负责人"), owner ?: "*", listOf("*" to tr("全部")) + owners.map { it to if (it == me) tr("我") else it }) { owner = it.takeUnless { it == "*" } }
    Choose(tr("状态"), status, listOf("open" to tr("未完成"), "done" to tr("已完成"), "" to tr("全部"))) { status = it }
    undo?.let { row -> TextButton({ change(row, row.getString("status")) }) { Text(tr("撤销移出待办")) } }
    if (groups.isEmpty()) { Empty(tr("暂无待办"), icon); return }
    LazyColumn(contentPadding = PaddingValues(bottom = 100.dp)) {
        groups.forEach { (id, items) ->
            item { SectionTitle(items.first().optString("title")) }
            items(items, key = { it.getLong("id") }) { row ->
                var menu by remember { mutableStateOf(false) }
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Checkbox(row.optString("status") == "done", { change(row, if (it) "done" else "open") })
                    Column(Modifier.weight(1f).clickable { app.select(id, row.optDouble("t", 0.0)) }.padding(vertical = 10.dp)) {
                        Text(row.getString("text"))
                        Hint(listOf(row.optString("owner"), row.optString("due")).filter(String::isNotBlank).joinToString(" · "))
                    }
                    Box {
                        Action(R.drawable.ic_more, tr("更多")) { menu = true }
                        DropdownMenu(menu, { menu = false }) { DropdownMenuItem({ Text(tr("移出待办")) }, { menu = false; change(row, "dismissed") }) }
                    }
                }
            }
        }
    }
}

@Composable private fun Voices(app: Notebook, icon: Int) {
    var people by remember { mutableStateOf(emptyList<String>()) }
    var removed by remember { mutableStateOf("") }
    var deleting by remember { mutableStateOf("") }
    var recording by remember { mutableStateOf("") }
    var name by remember { mutableStateOf("") }
    var adding by remember { mutableStateOf(false) }
    var consent by remember { mutableStateOf(false) }
    var records by remember { mutableStateOf(emptyList<JSONObject>()) }
    fun load(method: String, value: String = "") = app.attempt {
        val data = call(method, "value" to value, "enabled" to (method == "voiceAdd"), "id" to recording) as JSONObject
        people = data.strings("names")
        removed = if (method == "voiceDelete") value else ""
        adding = false
        app.refresh()
    }
    LaunchedEffect(Unit) { load("voiceList") }
    if (adding) {
        BackHandler { adding = false }
        Column(Modifier.verticalScroll(rememberScrollState()).padding(bottom = 100.dp)) {
            Hint(tr("请选择开头 20 秒只有一人说话的录音。"))
            Choose(tr("录音"), recording, records.map { it.getString("id") to it.getString("title") }) { recording = it }
            OutlinedTextField(name, { name = it }, label = { Text(tr("姓名")) }, singleLine = true)
            if (name.trim() in people) Hint(tr("已录入「{0}」的声纹", name.trim()), true)
            Row {
                TextButton({ adding = false }) { Text(tr("取消")) }
                Button({ consent = true }, enabled = recording.isNotBlank() && name.isNotBlank() && name.trim() !in people) { Text(tr("录入声纹")) }
            }
        }
        if (consent) Prompt(tr("录入声纹"), tr("录入后将自动识别此人，请先征得对方同意。"), tr("已取得同意"), { consent = false }) {
            consent = false; load("voiceAdd", name.trim())
        }
        return
    }
    Row {
        TextButton({ app.attempt {
            records = (call("open") as JSONObject).rows("records").filter { it.optBoolean("audio") && !it.busy }
            if (records.isEmpty()) app.error = tr("暂无录音") else { name = ""; recording = ""; adding = true }
        } }) { Text(tr("录入声纹")) }
        if (removed.isNotBlank()) TextButton({ load("undoVoiceDelete", removed) }) { Text(tr("撤销")) }
    }
    if (people.isEmpty()) Empty(tr("暂无声纹"), icon)
    else LazyColumn(contentPadding = PaddingValues(bottom = 100.dp)) {
        items(people) { person -> Row(verticalAlignment = Alignment.CenterVertically) {
            Text(person, Modifier.weight(1f))
            TextButton({ deleting = person }) { Text(tr("删除")) }
        } }
    }
    if (deleting.isNotEmpty()) Prompt(tr("删除声纹"), deleting, tr("删除"), { deleting = "" }) {
        load("voiceDelete", deleting); deleting = ""
    }
}
