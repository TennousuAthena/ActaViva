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

import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.compose.foundation.text.selection.SelectionContainer

private fun String.entries() = split(',', '，', '\n', '、').map { it.trim() }.filter { it.isNotBlank() }.distinct()

@Composable fun Preferences(app: Notebook, page: String, config: JSONObject, back: () -> Unit) {
    BackHandler { back() }
    val title = when (page) {
        "general" -> tr("通用")
        "words" -> tr("词表")
        "about" -> tr("关于")
        else -> tr("类型和标签")
    }
    Column {
        PageTitle(title, back)
        Box(Modifier.widthIn(max = 740.dp).fillMaxSize().align(Alignment.CenterHorizontally).padding(horizontal = 24.dp)) {
            when (page) {
                "general" -> General(app, config, back)
                "about" -> About(app)
                else -> Catalog(app, page == "words")
            }
        }
    }
}

@Composable private fun General(app: Notebook, config: JSONObject, back: () -> Unit) {
    var name by rememberSaveable { mutableStateOf(config.optString("owner")) }
    var aliases by rememberSaveable { mutableStateOf(config.strings("aliases").joinToString(", ")) }
    val context = androidx.compose.ui.platform.LocalContext.current
    Column(Modifier.verticalScroll(rememberScrollState()).padding(vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Choose(tr("外观"), app.theme, listOf("" to tr("跟随系统"), "light" to tr("浅色"), "dark" to tr("深色")), app::appearance)
        Option(tr("语言"), app.locale.getDisplayName(app.locale)) {
            val intent = if (Build.VERSION.SDK_INT >= 33) Intent(Settings.ACTION_APP_LOCALE_SETTINGS, Uri.parse("package:" + app.packageName))
                else Intent(Settings.ACTION_LOCALE_SETTINGS)
            runCatching { context.startActivity(intent) }.onFailure { app.error = tr("操作失败") }
        }
        OutlinedTextField(name, { name = it }, Modifier.fillMaxWidth(), singleLine = true, label = { Text(tr("我的名字")) })
        OutlinedTextField(aliases, { aliases = it }, Modifier.fillMaxWidth(), label = { Text(tr("别名")) })
        Button({ app.attempt {
            call("owner", "value" to name.trim(), "values" to JSONArray(aliases.entries())); app.refresh(); back()
        } }, enabled = name.isNotBlank()) { Text(tr("保存")) }
    }
}

@Composable private fun About(app: Notebook) {
    var project by remember { mutableStateOf<JSONObject?>(null) }
    var file by rememberSaveable { mutableIntStateOf(0) }
    val context = androidx.compose.ui.platform.LocalContext.current
    LaunchedEffect(Unit) { project = call("project") as JSONObject }
    if (file != 0) {
        BackHandler { file = 0 }
        val paragraphs = remember(file) { app.resources.openRawResource(file).bufferedReader().use { it.readText() }.split("\n\n") }
        Column {
            TextButton({ file = 0 }) { Text(tr("关闭")) }
            LazyColumn(verticalArrangement = Arrangement.spacedBy(12.dp)) { items(paragraphs) { SelectionContainer { Text(it.trimStart('#', ' ')) } } }
        }
    } else Column(Modifier.verticalScroll(rememberScrollState())) {
        project?.let { p ->
            SectionTitle(tr("版本 {0}", p.getString("build")))
            for ((key, label) in listOf("website" to tr("官网"), "github" to "GitHub")) Option(label) {
                runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(p.getString(key)))) }.onFailure { app.error = tr("操作失败") }
            }
        }
        Option(tr("隐私政策")) { file = when {
            app.locale.language != "zh" -> R.raw.privacy_en
            app.locale.script == "Hant" || app.locale.country in listOf("TW", "MO", "HK") -> R.raw.privacy_tw
            else -> R.raw.privacy_zh
        } }
        Option(tr("许可")) { file = R.raw.license }
        Option(tr("第三方许可")) { file = R.raw.licenses }
    }
}

private data class Entry(val group: String, val row: JSONObject = JSONObject()) {
    val name = if (group == "words") row.optString("word") else row.optString("name")
}

@Composable private fun Catalog(app: Notebook, words: Boolean) {
    var data by remember { mutableStateOf(JSONObject()) }
    var editing by remember { mutableStateOf<Entry?>(null) }
    var removing by remember { mutableStateOf<Entry?>(null) }
    var applying by remember { mutableStateOf<Entry?>(null) }
    var undo by remember { mutableStateOf<(() -> Unit)?>(null) }
    var filter by rememberSaveable { mutableStateOf("") }
    LaunchedEffect(Unit) { data = call("words") as JSONObject }
    fun change(method: String, vararg fields: Pair<String, Any>) {
        app.attempt {
            val result = call(method, *fields) as JSONObject
            data = if (method == "importWords") call("words") as JSONObject else result
            editing = null; app.refresh(); app.reloadDetail()
            undo = when (method) {
                "dropWord" -> ({ change("restoreWord", "word" to result.getJSONObject("removed")) })
                "applyWord" -> ({ change("undoWords", "corrections" to result.getJSONArray("corrections")) })
                "importWords" -> ({ change("undoPaste", "index" to result.getInt("undo")) })
                else -> null
            }
        }
    }
    val kinds = data.rows("kinds")
    LazyColumn(Modifier.fillMaxWidth(), contentPadding = PaddingValues(bottom = 56.dp)) {
        if (words) item {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(tr("按词表自动更正新录音"), Modifier.weight(1f))
                Switch(data.optBoolean("autofix"), { change("autofix", "enabled" to it) })
            }
            FlowRow {
                TextButton({ editing = Entry("words") }) { Text(tr("添加词条")) }
                TextButton({ editing = Entry("paste") }) { Text(tr("粘贴导入")) }
                undo?.let { TextButton(it) { Text(tr("撤销")) } }
            }
            OutlinedTextField(filter, { filter = it }, Modifier.fillMaxWidth(), label = { Text(tr("搜索词表")) })
            if (data.rows("words").isEmpty()) Hint(tr("暂无词条"))
        }
        for (group in if (words) listOf("words") else listOf("kinds", "tags")) {
            if (!words) item { SectionTitle(if (group == "kinds") tr("类型") else tr("标签")) }
            itemsIndexed(data.rows(group).filter { !words || it.optString("word").contains(filter, true) }) { i, row ->
                val entry = Entry(group, row)
                val count = data.optJSONObject("hits")?.optInt(entry.name) ?: 0
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.weight(1f)) { Option(entry.name, row.optString("note")) { editing = entry } }
                    if (words && count > 0) TextButton({ applying = entry }) { Text(tr("更正 {0} 处", count)) }
                    Box {
                        var expanded by remember { mutableStateOf(false) }
                        Action(R.drawable.ic_more, tr("更多")) { expanded = true }
                        DropdownMenu(expanded, { expanded = false }) {
                            if (group == "kinds") {
                                if (i > 0) DropdownMenuItem({ Text(tr("上移")) }, { expanded = false; change("moveKind", "id" to row.getString("id"), "index" to -1) })
                                if (i < kinds.lastIndex) DropdownMenuItem({ Text(tr("下移")) }, { expanded = false; change("moveKind", "id" to row.getString("id"), "index" to 1) })
                            }
                            DropdownMenuItem({ Text(tr("删除")) }, { expanded = false; removing = entry })
                        }
                    }
                }
            }
            if (!words) item {
                TextButton({ editing = Entry(group) }, enabled = group != "tags" || app.shelf!!.optInt("total") > 0) {
                    Text(if (group == "tags") tr("新标签") else tr("新类型"))
                }
            }
        }
    }
    editing?.let { e ->
        EditEntry(e, app, kinds, { editing = null }) { method, fields -> change(method, *fields) }
    }
    applying?.let { e ->
        Prompt(tr("更正录音库中的 {0} 处？", data.getJSONObject("hits").getInt(e.name)), tr("可撤销"), tr("更正"), { applying = null }) {
            applying = null; change("applyWord", "value" to e.name)
        }
    }
    removing?.let { e ->
        var target by remember { mutableStateOf("auto") }
        val count = e.row.optInt("count")
        AlertDialog(onDismissRequest = { removing = null }, title = { Text(tr("删除「{0}」？", e.name)) }, text = {
            if (words) Text(tr("可撤销")) else if (e.group == "tags") Text(tr("将从 {0} 条录音中移除", count))
            else if (count > 0) Choose(tr("将 {0} 条录音改为", count), target, listOf("auto" to tr("由 AI 判断")) + kinds.filter { it != e.row }.map { it.getString("id") to it.getString("name") }) { target = it }
        }, dismissButton = { TextButton({ removing = null }) { Text(tr("取消")) } }, confirmButton = {
            TextButton({
                removing = null
                when (e.group) {
                    "words" -> change("dropWord", "value" to e.name)
                    "tags" -> change("dropTag", "value" to e.name)
                    else -> change("dropKind", "id" to e.row.getString("id"), "value" to target)
                }
            }) { Text(tr("删除")) }
        })
    }
}

@Composable private fun EditEntry(e: Entry, app: Notebook, kinds: List<JSONObject>, close: () -> Unit, save: (String, Array<Pair<String, Any>>) -> Unit) {
    var name by rememberSaveable { mutableStateOf(e.name) }
    var note by rememberSaveable { mutableStateOf(e.row.optString(if (e.group == "words") "note" else "hint")) }
    var heard by rememberSaveable { mutableStateOf(e.row.strings("heard").joinToString(", ")) }
    var target by rememberSaveable { mutableStateOf("") }
    var base by rememberSaveable { mutableStateOf(e.row.optString("base", "other")) }
    val add = e.name.isEmpty()
    val label = when (e.group) { "paste" -> tr("粘贴导入"); "words" -> tr("修改写法"); "tags" -> tr("标签名"); else -> tr("类型名称") }
    AlertDialog(onDismissRequest = close, title = { Text(label) }, text = {
        Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            OutlinedTextField(name, { name = it }, Modifier.fillMaxWidth(), singleLine = e.group != "paste")
            if (e.group == "words") {
                OutlinedTextField(note, { note = it }, label = { Text(tr("说明")) })
                OutlinedTextField(heard, { heard = it }, label = { Text(tr("误识写法…")) })
            }
            if (e.group == "kinds") {
                if (!e.row.optBoolean("built_in")) Choose(tr("纪要格式"), base, kinds.filter { it.optBoolean("built_in") }.map { it.getString("id") to it.getString("name") }) { base = it }
                OutlinedTextField(note, { note = it }, label = { Text(tr("纪要要求")) })
            }
            if (add && e.group == "tags") Choose(tr("录音"), target, app.shelf!!.rows("records").map { it.getString("id") to it.getString("title") }) { target = it }
        }
    }, dismissButton = { TextButton(close) { Text(tr("取消")) } }, confirmButton = {
        TextButton({
            when (e.group) {
                "paste" -> save("importWords", arrayOf("value" to name, "enabled" to true))
                "words" -> save(if (add) "addWord" else "updateWord", arrayOf("value" to name.trim(), "was" to if (add) note else e.name, "values" to JSONArray(heard.entries()), "word" to e.row, "note" to note))
                "kinds" -> save(if (add) "addKind" else "updateKind", arrayOf("id" to if (add) base else e.row.getString("id"), "folder" to base, "value" to name.trim(), "was" to note))
                else -> save(if (add) "addTag" else "renameTag", arrayOf("id" to target, "value" to name.trim(), "was" to e.name))
            }
        }, enabled = name.isNotBlank() && (!add || e.group != "tags" || target.isNotBlank())) { Text(tr("保存")) }
    })
}
