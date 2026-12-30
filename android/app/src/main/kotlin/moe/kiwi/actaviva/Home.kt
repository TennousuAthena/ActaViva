package moe.kiwi.actaviva

import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import org.json.JSONObject
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.input.ImeAction
import java.time.LocalDateTime
import java.time.format.DateTimeFormatter

private fun String.localTime(): LocalDateTime? = runCatching {
    LocalDateTime.parse(take(19).replace(' ', 'T'))
}.getOrNull()

@Composable fun Home(app: Notebook, shelf: JSONObject) {
    var folder by rememberSaveable { mutableStateOf("") }
    var kind by rememberSaveable { mutableStateOf("") }
    var filters by remember { mutableStateOf(false) }
    val kinds = remember(shelf) { shelf.rows("kinds").associate { it.getString("id") to it.getString("name") } + ("auto" to tr("未分类")) }
    val folders = remember(shelf) { shelf.rows("folders").map { it.getString("path") } }
    val rows = remember(shelf, kind, folder) { shelf.rows("records").filter {
        (kind.isEmpty() || it.getString("kind") == kind) &&
            (folder.isEmpty() || it.getString("folder") == folder || it.getString("folder").startsWith(folder + "/"))
    }.groupBy { it.optString("date").take(7) } }
    val locale = app.locale
    fun format(skeleton: String) = DateTimeFormatter.ofPattern(android.text.format.DateFormat.getBestDateTimePattern(locale, skeleton), locale)
    val month = remember(locale) { format("yMMMM") }
    val day = remember(locale) { format("MMMdHm") }
    val focus = LocalFocusManager.current
    Column {
        Row(Modifier.fillMaxWidth().padding(start = 24.dp, end = 12.dp, top = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(tr("录音"), Modifier.weight(1f), style = MaterialTheme.typography.headlineLarge)
            ImportButton(app, shelf.getJSONObject("config"))
            Box {
                Action(R.drawable.ic_filter, tr("筛选录音")) { filters = true }
                DropdownMenu(filters, { filters = false }) {
                    Text(tr("类型@@标题"), Modifier.padding(16.dp, 8.dp), color = muted)
                    for ((id, name) in kinds) DropdownMenuItem(text = { Text(name, color = if (kind == id) accent else ink) },
                        onClick = { kind = if (kind == id) "" else id; filters = false })
                    if (folders.isNotEmpty()) Text(tr("文件夹@@标题"), Modifier.padding(16.dp, 8.dp), color = muted)
                    for (path in folders) DropdownMenuItem(text = { Text(path, color = if (folder == path) accent else ink) },
                        onClick = { folder = if (folder == path) "" else path; filters = false })
                    DropdownMenuItem(text = { Text(tr("清除筛选")) }, onClick = { folder = ""; kind = ""; filters = false })
                }
            }
            Action(R.drawable.ic_user, tr("设置")) { app.settings = true }
        }
        if (app.importing) LinearProgressIndicator(Modifier.fillMaxWidth())
        val bg = MaterialTheme.colorScheme.surfaceContainer
        TextField(app.query, { app.refresh(it) },
            Modifier.padding(horizontal = 20.dp, vertical = 12.dp).fillMaxWidth(), singleLine = true,
            placeholder = { Text(tr("搜索录音")) }, leadingIcon = { Symbol(R.drawable.ic_search) },
            trailingIcon = { if (app.query.isNotEmpty()) Action(R.drawable.ic_x, tr("清除")) { app.refresh("") } },
            shape = RoundedCornerShape(24.dp), keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            keyboardActions = KeyboardActions(onSearch = { focus.clearFocus() }), colors = TextFieldDefaults.colors(
                focusedContainerColor = bg, unfocusedContainerColor = bg, focusedIndicatorColor = Color.Transparent,
                unfocusedIndicatorColor = Color.Transparent, cursorColor = accent))
        if (kind.isNotEmpty() || folder.isNotEmpty()) {
            Row(Modifier.padding(horizontal = 20.dp).horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (kind.isNotEmpty()) InputChip(true, { kind = "" }, { Text(kinds[kind] ?: kind) }, trailingIcon = { Symbol(R.drawable.ic_x, size = 16) })
                if (folder.isNotEmpty()) InputChip(true, { folder = "" }, { Text(folder) }, trailingIcon = { Symbol(R.drawable.ic_x, size = 16) })
            }
        }
        if (rows.isEmpty()) Empty(if (shelf.optInt("total") == 0) tr("暂无录音") else tr("无符合条件的录音"), R.drawable.ic_playlist)
        val list = rememberLazyListState()
        LaunchedEffect(app.query, kind, folder, shelf.optInt("total")) { list.scrollToItem(0) }
        LazyColumn(state = list, contentPadding = PaddingValues(bottom = 104.dp)) {
            for ((group, entries) in rows) {
                item(key = "month-" + group) {
                    val date = entries.first().getString("date").localTime()
                    Text(date?.format(month) ?: group, Modifier.padding(24.dp, 12.dp, 24.dp, 4.dp),
                        style = MaterialTheme.typography.bodyMedium, color = muted, fontWeight = FontWeight.SemiBold)
                }
                items(entries, key = { it.getString("id") }) { item ->
                    val hit = item.optJSONObject("hit")?.rows("lines")?.firstOrNull()
                    val date = item.optString("date").localTime()?.format(day)
                    val duration = clock(item.optDouble("duration", 0.0).toInt())
                    val metadata = listOfNotNull(date, duration, kinds[item.optString("kind")],
                        if (item.optBoolean("silent_sample")) tr("示例录音无声") else null)
                    Column(Modifier.fillMaxWidth().clickable {
                        focus.clearFocus(); app.select(item.getString("id"), hit?.optDouble("start", 0.0) ?: 0.0)
                    }.padding(horizontal = 24.dp, vertical = 14.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(item.optString("title"), style = MaterialTheme.typography.titleMedium)
                        FlowRow(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                            for (part in metadata) Text(part, style = MaterialTheme.typography.bodyMedium, color = muted)
                        }
                        if (hit != null) Text(clock(hit.getDouble("start").toInt()) + "   " + hit.getString("text"), color = accent, maxLines = 2, overflow = TextOverflow.Ellipsis)
                        else if (item.optString("summary").isNotBlank()) Text(item.getString("summary"), maxLines = 2, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodyMedium)
                        if (item.busy) Status(app, item)
                        else if (item.optBoolean("audioOnly")) Text(when {
                            shelf.getJSONObject("config").optBoolean("tinyReady") -> tr("未转写")
                            shelf.getJSONObject("config").optBoolean("tinySelected") -> tr("下载语言包后可在本机转写")
                            shelf.getJSONObject("config").getJSONObject("asr").has("consent") -> tr("未转写")
                            else -> tr("未设置转写服务")
                        }, color = muted, style = MaterialTheme.typography.bodyMedium)
                        if (!item.busy && item.optString("error").isNotEmpty()) Text(item.getString("error"), color = MaterialTheme.colorScheme.error)
                    }
                }
            }
        }
    }

}

@Composable fun DeviceSettings(app: Notebook, dismiss: () -> Unit) {
    val context = androidx.compose.ui.platform.LocalContext.current
    val restricted = app.getSystemService(android.app.ActivityManager::class.java).isBackgroundRestricted
    AlertDialog(onDismissRequest = dismiss, title = { Text(tr("设置")) }, text = {
        Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(tr("录音仅保存在此设备上，不包含在系统备份中。"))
            if (restricted) Text(tr("后台运行受限，锁屏后录音可能中断。"))
            TextButton({ context.startActivity(android.content.Intent(android.provider.Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                android.net.Uri.parse("package:" + app.packageName))) }) { Text(tr("系统设置")) }
            Text(context.getString(R.string.app_name) + "  " + context.packageManager.getPackageInfo(context.packageName, 0).versionName, color = muted)
        }
    }, confirmButton = { TextButton(dismiss) { Text(tr("完成")) } })
}
