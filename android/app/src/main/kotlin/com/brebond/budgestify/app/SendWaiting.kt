package com.brebond.budgestify.app

import android.content.Context
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.brebond.budgestify.BudgestifyApp
import com.brebond.budgestify.offline.Outbox
import java.util.concurrent.TimeUnit

/** Sends the entries typed offline once there is a network again, even with the app closed. */
class SendWaiting(context: Context, parameters: WorkerParameters) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        val graph = (applicationContext as BudgestifyApp).graph
        return when (graph.sendWaiting()) {
            Outbox.Sent.LATER -> Result.retry()
            else -> Result.success()
        }
    }

    companion object {
        fun schedule(context: Context) {
            val request = OneTimeWorkRequestBuilder<SendWaiting>()
                .setConstraints(Constraints(NetworkType.CONNECTED))
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 1, TimeUnit.MINUTES)
                .build()
            WorkManager.getInstance(context).enqueueUniqueWork("send-waiting", ExistingWorkPolicy.REPLACE, request)
        }
    }
}
