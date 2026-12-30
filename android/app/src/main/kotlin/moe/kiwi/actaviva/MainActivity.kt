package moe.kiwi.actaviva

import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.Settings
import androidx.activity.ComponentActivity
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily

class MainActivity : ComponentActivity() {
    private val book get() = application as Notebook
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        if (intent.action == "capture" && book.take.active) book.showCapture = true
        setContent { Theme { LibraryScreen(book) } }
    }
    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        if (intent.action == "capture" && book.take.active) book.showCapture = true
    }
    override fun onStart() { super.onStart(); book.visible = true }
    override fun onStop() {
        book.visible = false
        super.onStop()
        if (!isChangingConfigurations) book.player.pause()
    }
}

val blue = Color(0xFF0071E3)
val ink @Composable get() = MaterialTheme.colorScheme.onSurface
val muted @Composable get() = MaterialTheme.colorScheme.onSurfaceVariant
val accent @Composable get() = MaterialTheme.colorScheme.primary
val mono = FontFamily(Font(R.font.geist_mono))
private val geist = FontFamily(Font(R.font.geist), Font(R.font.geist_semibold, FontWeight.SemiBold))

@Composable private fun Theme(content: @Composable () -> Unit) {
    val dark = when ((LocalContext.current.applicationContext as Notebook).theme) { "dark" -> true; "light" -> false; else -> isSystemInDarkTheme() }
    val base = if (dark) darkColorScheme() else lightColorScheme()
    val surface = if (dark) Color(0xFF101010) else Color.White
    val text = if (dark) Color(0xFFF5F5F5) else Color(0xFF181818)
    val tint = if (dark) Color(0xFF73B7FF) else blue
    val soft = if (dark) Color(0xFF252525) else Color(0xFFF2F2F4)
    val gray = if (dark) Color(0xFFB5B5BA) else Color(0xFF67676C)
    val palette = base.copy(background = surface, surface = surface, surfaceContainerLow = soft,
        surfaceContainerHigh = soft, surfaceContainer = soft, surfaceVariant = soft, surfaceContainerHighest = soft,
        onSurface = text, onBackground = text, onSurfaceVariant = gray,
        primary = tint, onPrimary = if (dark) Color.Black else Color.White, secondary = tint,
        secondaryContainer = tint.copy(alpha = .13f), onSecondaryContainer = tint,
        primaryContainer = blue, onPrimaryContainer = Color.White, outline = gray, outlineVariant = gray.copy(alpha = .24f))
    fun style(size: Int, height: Int, weight: FontWeight = FontWeight.Normal) =
        TextStyle(fontFamily = geist, fontWeight = weight, fontSize = size.sp, lineHeight = height.sp)
    MaterialTheme(colorScheme = palette, typography = Typography(bodyLarge = style(16,24), bodyMedium = style(14,21),
        labelLarge = style(14,20,FontWeight.SemiBold), titleMedium = style(18,24,FontWeight.SemiBold),
        headlineLarge = style(30,38,FontWeight.SemiBold)), content = content)
}

@Composable fun Symbol(id: Int, label: String? = null, size: Int = 22) {
    Icon(painterResource(id), label, Modifier.size(size.dp))
}
@Composable fun Action(icon: Int, label: String, enabled: Boolean = true, onClick: () -> Unit) {
    IconButton(onClick, enabled = enabled, modifier = Modifier.size(48.dp)) { Symbol(icon, label) }
}
@Composable fun Primary(text: String, icon: Int, enabled: Boolean = true, onClick: () -> Unit) {
    Button(onClick, enabled = enabled, modifier = Modifier.heightIn(min = 48.dp),
        colors = ButtonDefaults.buttonColors(containerColor = blue, contentColor = Color.White)) {
        Symbol(icon, size = 18); Spacer(Modifier.width(8.dp)); Text(text)
    }
}
@Composable fun Empty(text: String, icon: Int) {
    Column(Modifier.fillMaxSize().padding(24.dp), horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically)) {
        CompositionLocalProvider(LocalContentColor provides muted) { Symbol(icon, size = 36); Text(text) }
    }
}
@Composable fun Prompt(title: String, body: String, button: String, dismiss: (() -> Unit)? = null, action: () -> Unit) {
    AlertDialog(onDismissRequest = { dismiss?.invoke() }, title = { Text(title) },
        text = { Text(body) }, confirmButton = { TextButton(action) { Text(button) } },
        dismissButton = { if (dismiss != null) TextButton(dismiss) { Text(tr("取消")) } })
}

@Composable private fun LibraryScreen(app: Notebook) {
    var tab by rememberSaveable { mutableIntStateOf(0) }
    var blocked by rememberSaveable { mutableStateOf(false) }
    val context = LocalContext.current
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        if (it[Manifest.permission.RECORD_AUDIO] == true || context.checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED)
            app.command(Recorder.START) else blocked = true
    }
    val start = {
        if (Platform.simulated) app.command(Recorder.START) else {
            val access = buildList {
                add(Manifest.permission.RECORD_AUDIO)
                if (Build.VERSION.SDK_INT >= 33) add(Manifest.permission.POST_NOTIFICATIONS)
            }
            permission.launch(access.toTypedArray())
        }
    }
    if (blocked) Prompt(tr("未获得麦克风权限"), tr("请在系统设置中允许「记得」使用麦克风"), tr("系统设置"), { blocked = false }) {
        blocked = false
        context.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:" + context.packageName)))
    }
    val shelf = app.shelf
    val active = app.take.active
    val capturing = app.showCapture && active
    val detail = app.detail
    val nested = capturing || detail != null || app.settings
    BackHandler(nested) { if (capturing) app.showCapture = false else if (app.settings) app.settings = false else app.select(null) }
    val titles = listOf(tr("录音"), tr("待办"), tr("问答"), tr("声纹"))
    val icons = listOf(R.drawable.ic_playlist, R.drawable.ic_checklist, R.drawable.ic_chatrounddots, R.drawable.ic_soundwave)
    Surface(Modifier.fillMaxSize()) {
        BoxWithConstraints(Modifier.fillMaxSize().safeDrawingPadding().imePadding()) {
            val rail = maxWidth >= 600.dp
            val wide = maxWidth >= 840.dp
            fun pick(index: Int) { tab = index; app.select(null); app.showCapture = false; app.settings = false }
            if (shelf != null) Row(Modifier.fillMaxSize()) {
                if (rail && !capturing) NavigationRail(containerColor = MaterialTheme.colorScheme.surface, windowInsets = WindowInsets(0)) {
                    Spacer(Modifier.height(24.dp))
                    titles.forEachIndexed { i, title ->
                        NavigationRailItem(tab == i, { pick(i) }, icon = { BadgedBox(badge = { if (i == 1 && shelf.optInt("mine") > 0) Badge { Text(shelf.optString("mine")) } }) { Symbol(icons[i]) } }, label = { Text(title) })
                    }
                }
                Scaffold(Modifier.weight(1f), contentWindowInsets = WindowInsets(0),
                    bottomBar = {
                        Column {
                            if (active && !capturing) MiniRecorder(app)
                            if (!rail && !nested) NavigationBar(windowInsets = WindowInsets(0)) {
                                titles.forEachIndexed { i, title ->
                                    NavigationBarItem(tab == i, { pick(i) }, icon = { BadgedBox(badge = { if (i == 1 && shelf.optInt("mine") > 0) Badge { Text(shelf.optString("mine")) } }) { Symbol(icons[i]) } }, label = { Text(title) })
                                }
                            }
                        }
                    }, floatingActionButton = {
                        if (!active && !nested) ExtendedFloatingActionButton(onClick = start, containerColor = blue, contentColor = Color.White,
                            icon = { Symbol(R.drawable.ic_microphone, tr("录音@@按钮")) }, text = { Text(tr("录音@@按钮")) })
                    }) { inset ->
                    Box(Modifier.fillMaxSize().padding(inset), contentAlignment = Alignment.TopCenter) {
                        Box(Modifier.widthIn(max = 1120.dp).fillMaxSize()) {
                            when {
                                capturing -> CaptureScreen(app)
                                app.settings -> SettingsPage(app, shelf.getJSONObject("config"))
                                app.single != null -> Questions(app, shelf, app.single!!)
                                detail != null -> Recording(app, detail, wide)
                                tab == 0 -> Home(app, shelf)
                                else -> Secondary(app, shelf, tab, titles[tab], icons[tab])
                            }
                        }
                    }
                }
            }
        }
    }
    if (app.guide) {
        var busy by remember { mutableStateOf(false) }
        fun finish(import: Boolean) {
            if (busy) return
            busy = true
            app.attempt {
                try {
                    val id = if (import) {
                        if (app.guideSample.isNotEmpty()) app.guideSample else call("addSample") as String
                    } else ""
                    call("endGuide")
                    if (id.isNotEmpty()) app.guideSample = id
                    app.guide = false
                    app.refresh()
                    if (id.isNotEmpty()) app.select(id)
                } finally { busy = false }
            }
        }
        val has = app.guideSample.isNotEmpty()
        AlertDialog(onDismissRequest = {},
            title = { Text(if (has) tr("从示例录音开始") else tr("导入示例录音？")) },
            text = { Text(tr("录音保存在此设备上。开始录音前，请先征得参与者同意。")) },
            confirmButton = { TextButton({ finish(true) }, enabled = !busy) { Text(if (has) tr("打开") else tr("导入示例")) } },
            dismissButton = { TextButton({ finish(false) }, enabled = !busy) { Text(if (has) tr("完成") else tr("暂不导入")) } })
    }
    app.error?.let { message ->
        AlertDialog(onDismissRequest = { app.error = null }, text = { Text(message) }, confirmButton = {
            TextButton({ app.error = null }) { Text(tr("确定")) }
        })
    }
}

@Composable private fun MiniRecorder(app: Notebook) {
    val state = app.take
    Surface(color = MaterialTheme.colorScheme.surfaceContainer) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically) {
            Row(Modifier.weight(1f).heightIn(min = 48.dp).clickable { app.showCapture = true },
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Box(Modifier.size(10.dp).background(if (state.running) blue else muted, CircleShape))
                Text(clock(state.seconds), fontFamily = mono)
                if (!state.running) Text(state.label, style = MaterialTheme.typography.bodyMedium)
            }
            Primary(tr("停止"), R.drawable.ic_stop, state.phase != Phase.Saving) { app.command(Recorder.STOP) }
        }
    }
}

@Composable private fun CaptureScreen(app: Notebook) {
    val state = app.take
    val pause = state.running || state.phase == Phase.Interrupted
    val enabled = state.phase !in listOf(Phase.Saving, Phase.Starting)
    Column(Modifier.fillMaxSize()) {
        Action(R.drawable.ic_arrowleft, tr("返回")) { app.showCapture = false }
        Column(Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()).padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(20.dp, Alignment.CenterVertically), horizontalAlignment = Alignment.CenterHorizontally) {
            Text(state.label, style = MaterialTheme.typography.titleMedium)
            Text(clock(state.seconds), fontFamily = mono, fontSize = 44.sp, lineHeight = 52.sp)
            LinearProgressIndicator(progress = { state.level }, modifier = Modifier.widthIn(max = 300.dp).fillMaxWidth(.7f))
            if (app.captions.isNotBlank()) Text(app.captions.takeLast(170), Modifier.widthIn(max = 600.dp), style = MaterialTheme.typography.bodyLarge)
        }
        Row(Modifier.fillMaxWidth().padding(16.dp), horizontalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterHorizontally),
            verticalAlignment = Alignment.CenterVertically) {
            TextButton({ app.command(if (pause) Recorder.PAUSE else Recorder.RESUME) }, enabled = enabled) {
                Symbol(if (pause) R.drawable.ic_pause else R.drawable.ic_play, size = 18)
                Spacer(Modifier.width(8.dp)); Text(if (pause) tr("暂停") else tr("继续@@录音"))
            }
            Primary(tr("停止"), R.drawable.ic_stop, enabled) { app.command(Recorder.STOP) }
        }
    }
}
