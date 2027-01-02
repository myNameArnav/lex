package io.github.mynamearnav.lex.downloads

import android.content.Context
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import io.github.mynamearnav.lex.graph
import java.util.concurrent.TimeUnit

/** Tells the server how far someone got in a download once it can be reached, also when nobody opens the app again. */
class ProgressWorker(context: Context, parameters: WorkerParameters) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result = if (applicationContext.graph.downloads.send()) Result.retry() else Result.success()

    companion object {
        fun start(context: Context) {
            val work = OneTimeWorkRequestBuilder<ProgressWorker>()
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 1, TimeUnit.MINUTES)
                .build()
            WorkManager.getInstance(context).enqueueUniqueWork("progress", ExistingWorkPolicy.KEEP, work)
        }
    }
}
