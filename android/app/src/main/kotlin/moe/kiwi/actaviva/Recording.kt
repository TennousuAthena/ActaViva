package moe.kiwi.actaviva

import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.json.JSONObject
import java.text.DateFormat
import java.util.Date

val JSONObject.busy get() = optString("status") in listOf("processing", "queued")

@Composable fun Status(app: Notebook, item: JSONObject) {
    val text = when {
        item.optString("error").isNotBlank() -> item.optString("error")
        !app.online && !item.optBoolean("local") && item.optString("stage") != "index" -> tr("等待网络")
        item.optString("stage") == "transcribe" -> tr("转写中")
        item.optString("stage") == "notes" -> tr("生成纪要")
        else -> tr("处理中")
    }
    Hint(text)
    val percent = item.optDouble("progress", 0.0).toFloat()
    if (percent > 0f) LinearProgressIndicator({ percent.coerceAtMost(1f) }, Modifier.fillMaxWidth())
}

private data class Change(val method: String, val title: String, val index: Int, val was: String, val note: String = "")

@Composable fun Recording(app: Notebook, detail: JSONObject, wide: Boolean) {
    val item = detail.getJSONObject("item")
    val id = item.getString("id")
    val title = item.getString("title")
    var insights by rememberSaveable(id) { mutableStateOf(false) }
    var packs by rememberSaveable(id) { mutableStateOf(false) }
    val config = app.shelf!!.getJSONObject("config")
    if (insights) { Insights(app, detail) { insights = false }; return }
    if (packs) { LanguagePacks(app, config) { packs = false; app.refresh(); app.reloadDetail() }; return }
    val notes = detail.optJSONObject("notes")
    val lines = remember(detail) { detail.rows("lines") }
    val gaps = remember(detail) { detail.rows("interruptions") }
    val map = remember(detail) { detail.rows("topics").ifEmpty { notes?.rows("topics").orEmpty() } }
    val labels = listOf(tr("纪要"), tr("原文")) + if (map.isNotEmpty()) listOf(tr("思维导图")) else emptyList()
    var tab by rememberSaveable(id) { mutableIntStateOf(if (!wide && app.position > 0 && lines.isNotEmpty()) 1 else 0) }
    var menu by remember { mutableStateOf(false) }
    var edit by remember { mutableStateOf(false) }
    var choosing by remember { mutableStateOf("") }
    var removing by remember { mutableStateOf(false) }
    var name by rememberSaveable(id) { mutableStateOf(title) }
    var following by rememberSaveable(id) { mutableStateOf(true) }
    var change by remember(id) { mutableStateOf<Change?>(null) }
    var processing by remember(id) { mutableStateOf<Pair<String, JSONObject>?>(null) }
    val audioReady = config.optBoolean("tinyReady") || config.getJSONObject("asr").has("consent")
    val textReady = config.getJSONObject("llm").has("consent")
    val modify: (Change) -> Unit = {
        if (item.busy) app.error = tr("正在处理，完成后可修改原文") else change = it
    }
    fun revise(method: String, vararg fields: Pair<String, Any>) {
        app.attempt { call(method, "id" to id, *fields); app.refresh(); app.reloadDetail() }
    }
    val seek: (Float) -> Unit = { following = true; app.player.seek(it) }
    val locate: (Float) -> Unit = { time ->
        seek(time)
        if (lines.isNotEmpty()) tab = if (wide) 0 else 1
    }
    Column {
        Row(Modifier.fillMaxWidth().padding(4.dp), verticalAlignment = Alignment.CenterVertically) {
            Action(R.drawable.ic_arrowleft, tr("返回")) { app.select(null) }
            Text(title, Modifier.weight(1f), style = MaterialTheme.typography.titleMedium, maxLines = 2, overflow = TextOverflow.Ellipsis)
            Box {
                Action(R.drawable.ic_more, tr("更多")) { menu = true }
                DropdownMenu(menu, { menu = false }) {
                    DropdownMenuItem(text = { Text(tr("改名")) }, onClick = { menu = false; name = title; edit = true })
                    DropdownMenuItem(text = { Text(tr("移到")) }, onClick = { menu = false; choosing = "folder" })
                    DropdownMenuItem(text = { Text(tr("更改类型")) }, onClick = { menu = false; choosing = "kind" })
                    DropdownMenuItem({ Text(tr("问答")) }, { menu = false; app.single = Conversation(id) })
                    if (lines.isNotEmpty()) DropdownMenuItem({ Text(tr("洞察")) }, { menu = false; insights = true })
                    if (detail.optBoolean("undo")) DropdownMenuItem({ Text(tr("撤销上次修改")) }, {
                        menu = false; revise("undo")
                    }, enabled = !item.busy)
                    if (item.optBoolean("audio") && !item.optBoolean("silent_sample") && audioReady) DropdownMenuItem({ Text(tr("重新转写")) }, {
                        menu = false; processing = "transcribe" to config
                    }, enabled = !item.busy)
                    if (lines.isNotEmpty() && textReady) DropdownMenuItem({ Text(tr("生成纪要@@按钮")) }, {
                        menu = false; processing = "notes" to config
                    }, enabled = !item.busy)
                    DropdownMenuItem(text = { Text(tr("删除"), color = MaterialTheme.colorScheme.error) }, onClick = { menu = false; removing = true })
                }
            }
        }
        if (item.optBoolean("silent_sample")) Text(tr("示例录音无声"), Modifier.padding(horizontal = 24.dp), color = muted)
        if (detail.optString("gapNotice").isNotBlank()) {
            Column(Modifier.padding(horizontal = 20.dp, vertical = 4.dp)) {
                Text(detail.getString("gapNotice"), color = muted)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (config.optBoolean("tinyAvailable") && config.optBoolean("tinySelected")) {
                        TextButton({ packs = true }) { Text(tr("下载语言包")) }
                    }
                    if (item.optBoolean("audio") && !item.optBoolean("silent_sample") && audioReady) {
                        TextButton({ processing = "transcribe" to config }, enabled = !item.busy) { Text(tr("重新转写")) }
                    }
                }
            }
        }
        if (item.busy || item.optString("status") == "failed" || (item.optBoolean("audioOnly") && lines.isEmpty())) {
            Row(Modifier.padding(horizontal = 20.dp, vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    if (item.busy) Status(app, item)
                    else if (item.optString("error").isNotBlank()) Hint(item.getString("error"), true)
                    else Hint(if (audioReady) tr("未转写") else if (config.optBoolean("tinySelected")) tr("下载语言包后可在本机转写") else tr("未设置转写服务"))
                }
                if (!item.busy) {
                    val stage = item.optString("stage").takeIf { item.optString("status") == "failed" && it.isNotBlank() } ?: "transcribe"
                    if ((stage == "transcribe" && !audioReady) || (stage == "notes" && !textReady)) {
                        TextButton({ app.settings = true }) { Text(tr("设置")) }
                    } else TextButton({ if (stage == "index") revise("requeue", "value" to stage, "llm" to config.getJSONObject("llm")) else processing = stage to config }) { Text(if (item.optString("status") == "failed") tr("重试") else tr("处理")) }
                }
            }
        }
        @Composable fun segments() {
            val tabs = if (wide) listOf(0, 2) else labels.indices.toList()
            SingleChoiceSegmentedButtonRow(Modifier.padding(horizontal = 20.dp).fillMaxWidth()) {
                tabs.forEachIndexed { index, value ->
                    SegmentedButton(selected = tab == value || (wide && value == 0 && tab == 1), onClick = { tab = value },
                        shape = SegmentedButtonDefaults.itemShape(index, tabs.size), icon = {}) { Text(labels[value]) }
                }
            }
        }
        if (!wide) segments()
        Row(Modifier.weight(1f)) {
            if (wide || tab != 1) Column(Modifier.weight(1f)) {
                if (wide) { if (labels.size > 2) segments() else Header(tr("纪要")) }
                if (tab == 2) Outline(map, locate) else Notes(notes, gaps, detail, app.locale, locate, modify)
            }
            if (wide || tab == 1) Column(Modifier.weight(1f)) {
                if (wide) Header(tr("原文"))
                Transcript(app, lines, detail.optJSONObject("speakers"), following, { following = false }, seek, modify)
            }
        }
        if (detail.optString("audio").isNotEmpty()) Player(app, item.optDouble("duration").toFloat(), seek)
    }
    processing?.let { (stage, snapshot) ->
        val audio = stage == "transcribe"
        val warnings = buildList {
            if (audio && lines.isNotEmpty()) add(tr("重新转写会替换原文和纪要。"))
            add(snapshot.destinations(if (audio) 1 else 0))
        }
        Prompt(if (audio) tr("重新转写？") else tr("生成纪要@@按钮"), warnings.joinToString("\n"), tr("确定"), { processing = null }) {
            processing = null
            if (audio) app.requested.add(id)
            revise("requeue", "value" to stage, "asr" to snapshot.getJSONObject("asr"), "llm" to snapshot.getJSONObject("llm"))
        }
    }
    change?.let { c ->
        var text by remember(c) { mutableStateOf(c.was) }
        AlertDialog(onDismissRequest = { change = null }, title = { Text(c.title) }, text = {
            OutlinedTextField(text, { text = it }, singleLine = c.method == "speaker", maxLines = 8)
        }, confirmButton = { TextButton({
            change = null
            revise(c.method, "index" to c.index, "was" to c.was, "note" to c.note, "value" to text.trim())
        }, enabled = text.isNotBlank() && text.trim() != c.was) { Text(tr("保存")) } },
            dismissButton = { TextButton({ change = null }) { Text(tr("取消")) } })
    }
    if (choosing.isNotEmpty()) {
        val folder = choosing == "folder"
        val choices = if (folder) app.shelf?.rows("folders").orEmpty().associate { it.getString("path") to it.getString("path") }
            else app.shelf?.rows("kinds").orEmpty().associate { it.getString("id") to it.getString("name") } + ("auto" to tr("未分类"))
        var newName by rememberSaveable { mutableStateOf("") }
        fun applyChoice(value: String, create: Boolean = false) {
            choosing = ""
            app.attempt {
                val path = if (create) call("newFolder", "value" to value) as String else value
                if (folder) call("move", "id" to id, "folder" to path)
                else call("classify", "id" to id, "value" to value, "values" to item.getJSONArray("tags"))
                app.reloadDetail()
                app.refresh()
            }
        }
        AlertDialog(onDismissRequest = { choosing = "" }, title = { Text(if (folder) tr("移到") else tr("更改类型")) },
            text = { Column(Modifier.verticalScroll(rememberScrollState())) {
                if (folder && item.optString("folder").isNotEmpty()) DropdownMenuItem(text = { Text(tr("移出文件夹")) }, onClick = { applyChoice("") })
                for ((value, label) in choices) DropdownMenuItem(text = { Text(label) }, enabled = value != item.optString(choosing), onClick = { applyChoice(value) })
                if (folder) TextField(newName, { newName = it }, label = { Text(tr("新建文件夹")) }, singleLine = true)
            } }, confirmButton = { if (folder) TextButton({ applyChoice(newName.trim(), true) }, enabled = newName.isNotBlank()) { Text(tr("移动")) } },
            dismissButton = { TextButton({ choosing = "" }) { Text(tr("取消")) } })
    }
    if (edit) AlertDialog(onDismissRequest = { edit = false }, title = { Text(tr("改名")) },
        text = { TextField(name, { name = it }, singleLine = true) }, confirmButton = {
            TextButton({ edit = false; app.attempt {
                call("rename", "id" to id, "value" to name.trim()); item.put("title", name.trim())
                app.detail = JSONObject(detail.toString()); app.refresh()
            } }, enabled = name.isNotBlank()) { Text(tr("保存")) }
        }, dismissButton = { TextButton({ edit = false }) { Text(tr("取消")) } })
    if (removing) Prompt(tr("删除「{0}」？", title), tr("录音库中的音频、原文、纪要和相关待办将一并删除，无法恢复。"), tr("删除"), { removing = false }) {
        removing = false
        app.attempt { app.player.pause(); call("delete", "id" to id); app.select(null); app.refresh() }
    }
}

@Composable private fun Header(text: String) {
    Text(text, Modifier.padding(horizontal = 24.dp, vertical = 12.dp), style = MaterialTheme.typography.titleMedium)
}

@Composable private fun Notes(notes: JSONObject?, gaps: List<JSONObject>, detail: JSONObject, locale: java.util.Locale, locate: (Float) -> Unit, modify: (Change) -> Unit) {
    fun note(key: String, index: Int, text: String) = { modify(Change("editNote", tr("修改纪要"), index, text, key)) }
    if (notes == null && gaps.isEmpty()) { Empty(tr("暂无纪要"), R.drawable.ic_playlist); return }
    LazyColumn(contentPadding = PaddingValues(24.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
        if (gaps.isNotEmpty()) {
            item { Text(tr("录音中断 {0} 次", gaps.size), style = MaterialTheme.typography.titleMedium) }
            items(gaps) { gap ->
                val time = gap.getLong("frame").toFloat() / RATE
                fun date(key: String) = DateFormat.getTimeInstance(DateFormat.MEDIUM, locale).format(Date((1000 * gap.getDouble(key)).toLong()))
                val end = if (gap.has("resumed")) date("resumed") else tr("未恢复")
                Evidence(date("interrupted") + " – " + end, time, locate)
            }
        }
        if (notes == null) { item { Text(tr("暂无纪要"), color = muted) }; return@LazyColumn }
        if (notes.optString("summary").isNotBlank()) item {
            val text = notes.getString("summary")
            Text(text, Modifier.clickable(onClick = note("summary", 0, text)), lineHeight = 26.sp)
        }
        var offset = 0
        for ((index, topic) in notes.rows("topics").withIndex()) {
            val base = offset
            val points = topic.rows("points")
            offset += points.size
            val heading = topic.optString("title")
            item { Evidence(heading, Float.NaN, locate, true, note("topic", index, heading)) }
            val description = topic.optString("summary")
            if (description.isNotEmpty()) item { Text(description, Modifier.clickable(onClick = note("description", index, description))) }
            itemsIndexed(points) { i, point ->
                val text = point.optString("text")
                Evidence(text, point.optDouble("t").toFloat(), locate, edit = note("point", base + i, text))
            }
        }
        for ((key, label) in listOf("conclusions" to detail.optString("conclusions"), "todos" to tr("待办"), "questions" to detail.optString("questions"))) {
            val entries = notes.rows(key)
            if (entries.isNotEmpty()) {
                item { Text(label, Modifier.padding(top = 24.dp), style = MaterialTheme.typography.titleMedium) }
                itemsIndexed(entries) { index, entry ->
                    val text = entry.optString("text")
                    Evidence(text, entry.optDouble("t").toFloat(), locate, edit = if (key == "todos") null else note(key, index, text))
                }
            }
        }
    }
}

@Composable private fun Evidence(text: String, time: Float, seek: (Float) -> Unit, heading: Boolean = false, edit: (() -> Unit)? = null) {
    Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).combinedClickable(onLongClick = edit, onClick = { if (time.isFinite()) seek(time) else edit?.invoke() }).padding(vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(text, Modifier.weight(1f), style = if (heading) MaterialTheme.typography.titleMedium else MaterialTheme.typography.bodyLarge)
        if (time.isFinite()) Text(clock(time.toInt()), fontFamily = mono, fontSize = 14.sp, color = accent)
    }
}

@Composable private fun Outline(branches: List<JSONObject>, locate: (Float) -> Unit) {
    LazyColumn(contentPadding = PaddingValues(24.dp), verticalArrangement = Arrangement.spacedBy(24.dp)) {
        items(branches) { branch ->
            var expanded by rememberSaveable { mutableStateOf(true) }
            Column {
                Row(Modifier.fillMaxWidth().heightIn(min = 48.dp).clickable { expanded = !expanded }, verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.size(10.dp).background(accent, CircleShape))
                    Text(branch.optString("title"), Modifier.padding(start = 16.dp), style = MaterialTheme.typography.titleMedium)
                }
                if (expanded) Row(Modifier.height(IntrinsicSize.Min)) {
                    VerticalDivider(Modifier.padding(start = 4.dp))
                    Column(Modifier.padding(start = 22.dp)) {
                        for (point in branch.rows("points")) Evidence(point.optString("text"), point.optDouble("start", point.optDouble("t")).toFloat(), locate)
                    }
                }
            }
        }
    }
}

@Composable private fun Transcript(app: Notebook, lines: List<JSONObject>, speakers: JSONObject?, follow: Boolean,
                                   manualScroll: () -> Unit, seek: (Float) -> Unit, modify: (Change) -> Unit) {
    if (lines.isEmpty()) { Empty(tr("暂无原文"), R.drawable.ic_soundwave); return }
    val list = rememberLazyListState()
    val current by remember(lines) { derivedStateOf {
        val at = app.position.toDouble()
        val hit = lines.binarySearchBy(at) { it.getDouble("start") }
        if (hit < 0) -hit - 2 else hit
    } }
    LaunchedEffect(list) { list.interactionSource.interactions.collect {
        if (it is androidx.compose.foundation.interaction.DragInteraction.Start) manualScroll()
    } }
    LaunchedEffect(follow, current) {
        if (follow && current >= 0 && current != list.firstVisibleItemIndex) list.animateScrollToItem(current)
    }
    LazyColumn(state = list, contentPadding = PaddingValues(24.dp), verticalArrangement = Arrangement.spacedBy(24.dp)) {
        itemsIndexed(lines) { index, line ->
            val number = line.getInt("speaker")
            val name = speakers?.optString(number.toString()).orEmpty().ifBlank {
                if (number < 0) tr("未识别") else tr("说话人{0}", number)
            }
            val at = line.getDouble("start").toFloat()
            Row(Modifier.fillMaxWidth().combinedClickable(onClick = { seek(at) }, onLongClick = {
                modify(Change("edit", tr("修改原文"), index, line.getString("text")))
            }), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Box(Modifier.size(36.dp).background(MaterialTheme.colorScheme.surfaceContainer, CircleShape), contentAlignment = Alignment.Center) {
                    Text(name.take(1), fontWeight = FontWeight.SemiBold, fontSize = 14.sp, maxLines = 1)
                }
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(name, Modifier.weight(1f).clickable { modify(Change("speaker", tr("改名"), number, name)) }, fontWeight = FontWeight.SemiBold)
                        Text(clock(at.toInt()), fontFamily = mono, color = if (current == index) accent else muted, fontSize = 14.sp)
                    }
                    Text(line.getString("text"), lineHeight = 26.sp, color = if (current == index) accent else ink)
                }
            }
        }
    }
}

@Composable private fun Player(app: Notebook, duration: Float, seek: (Float) -> Unit) {
    val enabled = !app.take.active
    var drag by remember { mutableStateOf<Float?>(null) }
    val time = drag ?: app.position
    Column(Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 4.dp)) {
        Slider(time, { drag = it }, enabled = enabled, valueRange = 0f..duration.coerceAtLeast(.1f),
            onValueChangeFinished = { drag?.let(seek); drag = null })
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.SpaceBetween) {
            Text(clock(time.toInt()), fontFamily = mono, fontSize = 13.sp, color = muted)
            Action(R.drawable.ic_backward15seconds, tr("后退 15 秒"), enabled) { seek(time - 15f) }
            Action(if (app.playing) R.drawable.ic_pause else R.drawable.ic_play, if (app.playing) tr("暂停") else tr("播放"), enabled) { app.player.toggle() }
            Action(R.drawable.ic_forward15seconds, tr("前进 15 秒"), enabled) { seek(time + 15f) }
            Text(clock(duration.toInt()), fontFamily = mono, fontSize = 13.sp, color = muted)
        }
    }
}
