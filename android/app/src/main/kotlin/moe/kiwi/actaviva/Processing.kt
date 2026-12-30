package moe.kiwi.actaviva

import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.ComponentName
import android.net.ConnectivityManager
import android.net.Network
import kotlinx.coroutines.*
import kotlinx.coroutines.channels.Channel

import android.app.*
import android.content.Intent
import android.os.Build
import android.os.PersistableBundle
import org.json.JSONArray

// Grants cover one stage of one recording. The Go queue remains the only
// executor. In particular a redelivered job cannot issue a second POST.
class Processing : JobService() {
    companion object {
        fun plan(app: Notebook, plan: JSONArray) {
            val jobs = app.getSystemService(JobScheduler::class.java)
            val pending = jobs.allPendingJobs.filter { it.service.className == Processing::class.java.name }
            val slots = (2..5).filter { slot -> pending.none { it.id == slot } }.iterator()
            for (i in 0 until plan.length()) {
                val row = plan.getJSONObject(i)
                val id = row.getString("id")
                val work = row.getString("work")
                if (pending.any { it.extras.getString("id") == id }) continue
                if (!slots.hasNext()) break
                val slot = slots.next()
                val bytes = row.getLong("bytes")
                val explicit = app.requested.remove(id) && app.visible && work == "upload" && bytes >= 600 * 32000
                fun job() = JobInfo.Builder(slot, ComponentName(app, Processing::class.java))
                    .setExtras(PersistableBundle().apply { putString("id", id); putString("work", work) })
                    .apply { if (work != "local" && work != "archive") setRequiredNetworkType(JobInfo.NETWORK_TYPE_ANY) }
                // UIDT is only for an explicit, visible request. If the app
                // went to background first, use the ordinary resumable path.
                if (explicit && Build.VERSION.SDK_INT >= 34 && runCatching {
                    jobs.schedule(job().setEstimatedNetworkBytes(1024, bytes).setUserInitiated(true).build())
                }.getOrNull() == JobScheduler.RESULT_SUCCESS) continue
                if (jobs.schedule(job().build()) != JobScheduler.RESULT_SUCCESS) app.error = tr("操作失败")
            }
        }
    }
    private val running = mutableMapOf<Int, Job>()
    private fun grant(params: JobParameters, active: Boolean, reason: String = "") = (application as Notebook).attempt {
        (application as Notebook).opened.await()
        call("grantWork", "id" to params.extras.getString("id").orEmpty(), "value" to params.extras.getString("work").orEmpty(),
            "enabled" to active, "was" to reason)
    }
    private fun notifyTransfer(params: JobParameters, progress: Int) {
        if (Build.VERSION.SDK_INT < 34 || !params.isUserInitiatedJob) return
        val channel = NotificationChannel("upload", tr("转写中"), NotificationManager.IMPORTANCE_LOW)
        getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        val notification = Notification.Builder(this, channel.id).setSmallIcon(R.drawable.ic_microphone)
            .setContentTitle(tr("转写中")).setContentIntent(open).setOnlyAlertOnce(true).setOngoing(true)
            .setProgress(100, progress, progress == 0).build()
        setNotification(params, 200 + params.jobId, notification, JOB_END_NOTIFICATION_POLICY_REMOVE)
    }
    override fun onStartJob(params: JobParameters): Boolean {
        val app = application as Notebook
        notifyTransfer(params, 0)
        running[params.jobId] = app.scope.launch {
            try {
                grant(params, true).join()
                var last = 0
                while (isActive) {
                    val plan = call("jobPlan") as JSONArray
                    val row = (0 until plan.length()).map { plan.getJSONObject(it) }.find {
                        it.getString("id") == params.extras.getString("id") && it.getString("work") == params.extras.getString("work")
                    } ?: break
                    val progress = (row.optDouble("progress", 0.0) * 100).toInt()
                    if (last != progress) { notifyTransfer(params, progress); last = progress }
                    delay(900)
                }
                grant(params, false).join()
                jobFinished(params, false)
                running.remove(params.jobId)
                delay(250)
                app.refresh()
            } catch (_: Exception) { if (isActive) { grant(params, false); jobFinished(params, true) } }
        }
        return true
    }
    override fun onStopJob(params: JobParameters): Boolean {
        running.remove(params.jobId)?.cancel()
        val reason = if (Build.VERSION.SDK_INT >= 31) when (params.stopReason) {
            JobParameters.STOP_REASON_TIMEOUT -> "timeout"
            JobParameters.STOP_REASON_QUOTA -> "quota"
            JobParameters.STOP_REASON_CONSTRAINT_CONNECTIVITY -> "network"
            JobParameters.STOP_REASON_USER -> "user"
            else -> "system"
        } else "system"
        grant(params, false, reason)
        return reason != "user"
    }
}

fun Notebook.monitorNetwork() {
    val network = getSystemService(ConnectivityManager::class.java)
    // A synchronous activeNetwork query during onLost can still return the old
    // network. Treat callbacks as authoritative. Serialize updates so that a
    // delayed reply cannot re-enable work after the last network disappeared.
    val changes = Channel<Boolean>(Channel.CONFLATED)
    network.registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) { changes.trySend(true) }
        override fun onLost(network: Network) { changes.trySend(false) }
    }, android.os.Handler(mainLooper))
    // Registration is on main. Seed before any callback can be dispatched.
    changes.trySend(network.activeNetwork != null)
    attempt {
        for (available in changes) {
            call("network", "enabled" to available)
            online = available
        }
    }
}
