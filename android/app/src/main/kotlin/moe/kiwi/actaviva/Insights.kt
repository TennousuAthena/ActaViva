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

import android.content.ClipData
import android.content.ClipboardManager

@Composable fun Insights(app: Notebook, detail: JSONObject, back: () -> Unit) {
    val entries = detail.rows("insights")
    val id = detail.getJSONObject("item").getString("id")
    val kinds = mapOf("sprout" to tr("发芽"), "critique" to tr("点评"), "interrogate" to tr("拷问"), "polish" to tr("润色"))
    val service = app.shelf!!.getJSONObject("config").getJSONObject("insight")
    var pending by remember { mutableStateOf("") }
    var remove by remember { mutableStateOf<JSONObject?>(null) }
    var task by remember { mutableStateOf<Job?>(null) }
    BackHandler { back() }
    Column {
        PageTitle(tr("洞察"), back)
        LazyColumn(Modifier.widthIn(max = 740.dp).fillMaxWidth().align(Alignment.CenterHorizontally), contentPadding = PaddingValues(24.dp), verticalArrangement = Arrangement.spacedBy(20.dp)) {
            item {
                if (!service.has("consent")) Option(tr("前往设置"), tr("未设置大模型")) { app.settings = true }
                else if (task != null) TextButton({ task?.cancel() }) { Text(tr("停止")) }
                else FlowRow { kinds.forEach { (kind, title) -> TextButton({ pending = kind }) { Text(title) } } }
                if (entries.isEmpty()) Hint(tr("暂无洞察"))
            }
            items(entries) { entry ->
                val title = kinds[entry.getString("kind")].orEmpty()
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(title, Modifier.weight(1f), fontWeight = FontWeight.SemiBold)
                    TextButton({ app.getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText(title, entry.getString("content"))) }) { Text(tr("复制")) }
                    TextButton({ remove = entry }) { Text(tr("删除")) }
                }
                Answer(JSONObject().put("answer", entry.getString("content")).put("refs", entry.optJSONObject("refs"))) { ref ->
                    back(); app.select(ref.optString("rec_id").ifBlank { id }, ref.optDouble("t", 0.0))
                }
            }
        }
    }
    if (pending.isNotEmpty()) {
        val kind = pending
        val label = kinds.getValue(kind)
        val title = if (entries.any { it.optString("kind") == kind }) tr("再生成一份「{0}」？", label) else tr("生成「{0}」？", label)
        val privacy = service.optJSONObject("privacy")
        val notice = listOf(privacy?.optString("text"), service.optString("destinations").ifBlank { service.getJSONObject("reach").optString("host") }, privacy?.optString("warning")).filterNot { it.isNullOrBlank() }.joinToString("\n")
        Prompt(title, if (kind == "sprout") tr("发芽还会使用其他录音的纪要。 {0}", notice) else notice, tr("生成"), { pending = "" }) {
            pending = ""
            task = app.attempt {
                try { call("insight", "id" to id, "value" to kind, "llm" to service); app.reloadDetail() }
                finally { task = null }
            }
        }
    }
    remove?.let { row ->
        Prompt(tr("删除这条「{0}」？", kinds.getValue(row.getString("kind"))), "", tr("删除"), { remove = null }) {
            remove = null; app.attempt { call("dropInsight", "id" to id, "index" to row.getInt("id")); app.reloadDetail() }
        }
    }
}
