package io.github.mynamearnav.lex.downloads

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.ForegroundInfo
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import io.github.mynamearnav.lex.Graph
import io.github.mynamearnav.lex.MainActivity
import io.github.mynamearnav.lex.R
import io.github.mynamearnav.lex.Shortcuts
import io.github.mynamearnav.lex.data.cardTitle
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.offline.Downloads
import io.github.mynamearnav.lex.offline.Moving
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.conflate
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.onEach
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.util.concurrent.TimeUnit
import io.github.mynamearnav.lex.core.R as Icons

/**
 * Keeps the app alive while it downloads, also when nobody has it open, and starts it again once
 * there is a network, after a restart of the phone, or when Android ended it.
 */
class DownloadWorker(context: Context, parameters: WorkerParameters) : CoroutineWorker(context, parameters) {
    private val graph = applicationContext.graph

    override suspend fun doWork(): Result {
        // Android forbids this to an app that isn't open. Then this has ten minutes, and goes on later.
        try { setForeground(getForegroundInfo()) } catch (e: CancellationException) { throw e } catch (_: IllegalStateException) { }
        val left = coroutineScope {
            val shown = launch { show() }
            graph.downloads.run().also { shown.cancel() }
        }
        if (left == Downloads.Left.Copies) Later.start(applicationContext, graph)
        return if (left == Downloads.Left.Tries) Result.retry() else Result.success()
    }

    private suspend fun show() {
        val manager = NotificationManagerCompat.from(applicationContext)
        combine(graph.downloads.moving, graph.downloads.all) { moving, all -> notification(moving, all.orEmpty().count { !it.ready }) to (moving?.id to moving?.percent) }
            .distinctUntilChanged { a, b -> a.second == b.second }
            .conflate()
            .onEach {
                // Without the permission it is only left out.
                try { manager.notify(ID, it.first) } catch (_: SecurityException) { }
                delay(1000)
            }.collect()
    }

    override suspend fun getForegroundInfo(): ForegroundInfo {
        val notification = notification(graph.downloads.moving.value, 0)
        return if (Build.VERSION.SDK_INT >= 29) ForegroundInfo(ID, notification, ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC) else ForegroundInfo(ID, notification)
    }

    private val Moving.percent get() = share?.let { (it * 100).toInt() }

    private fun notification(moving: Moving?, left: Int): Notification {
        val context = applicationContext
        context.getSystemService(NotificationManager::class.java).createNotificationChannel(NotificationChannel(CHANNEL, "Downloads", NotificationManager.IMPORTANCE_LOW))
        val item = graph.downloads.all.value?.firstOrNull { it.id == moving?.id }?.item
        val open = Intent(context, MainActivity::class.java).setAction(Shortcuts.DOWNLOADS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        val percent = moving?.percent
        return NotificationCompat.Builder(context, CHANNEL)
            .setSmallIcon(Icons.drawable.ic_download)
            .setContentTitle(item?.cardTitle(graph.preferences.current.value)?.let { "Downloading $it" } ?: if (graph.downloads.copies.value.isEmpty()) "Downloading" else "Your server is converting")
            .setContentText(if (left > 1) "${left - 1} more to go" else null)
            .setProgress(100, percent ?: 0, percent == null)
            .setOngoing(true).setOnlyAlertOnce(true).setSilent(true)
            .setContentIntent(PendingIntent.getActivity(context, 1, open, PendingIntent.FLAG_IMMUTABLE))
            .build()
    }

    companion object {
        private const val ID = 7
        private const val CHANNEL = "downloads"
        private const val WORK = "downloads"

        fun allowed(graph: Graph) = Constraints.Builder().setRequiredNetworkType(if (graph.downloads.wifiOnly.value) NetworkType.UNMETERED else NetworkType.CONNECTED).build()

        /** Starts now when there is a network that may be used, and as soon as there is one if not. */
        fun start(context: Context, graph: Graph) {
            val work = OneTimeWorkRequestBuilder<DownloadWorker>()
                .setConstraints(allowed(graph))
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 15, TimeUnit.SECONDS)
                .build()
            // One that runs already is ended and goes on in the new one, which may have to wait for another network.
            WorkManager.getInstance(context).enqueueUniqueWork(WORK, ExistingWorkPolicy.REPLACE, work)
        }
    }
}

/** Looks again after a while whether the server is done with the copies. To wait for them all the time would empty the battery. */
class Later(context: Context, parameters: WorkerParameters) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        applicationContext.graph.downloads.wake()
        return Result.success()
    }

    companion object {
        fun start(context: Context, graph: Graph) {
            val work = OneTimeWorkRequestBuilder<Later>().setConstraints(DownloadWorker.allowed(graph)).setInitialDelay(15, TimeUnit.MINUTES).build()
            WorkManager.getInstance(context).enqueueUniqueWork("copies", ExistingWorkPolicy.REPLACE, work)
        }
    }
}
