package com.brebond.budgestify.push

import android.Manifest
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.PackageManager
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.content.ContextCompat
import com.brebond.budgestify.MainActivity
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.PushDeviceInput
import com.brebond.budgestify.api.models.PushPlatform
import com.brebond.budgestify.app.AppGraph
import com.brebond.budgestify.ui.nav.Opened
import com.brebond.budgestify.ui.text
import kotlinx.coroutines.launch
import java.io.IOException

/** What gives this device an address to push to. The one implementation, FCM, lives in `src/push`. */
interface PushSource {
    suspend fun token(): String?
    fun forget()
}

/** Notifications on this device: its server knows an address and nothing else, texts come with each notification. */
class Push(private val context: Context, private val graph: AppGraph) {
    private val source = pushSource()
    private val prefs = context.getSharedPreferences("push", Context.MODE_PRIVATE)

    /** This build can receive notifications at all. */
    val supported get() = source != null
    val allowed get() = NotificationManagerCompat.from(context).areNotificationsEnabled()
    /** For the User signed in now: another one on this phone chooses for themselves. */
    val on get() = prefs.getString(DEVICE, null) != null && prefs.getString(OWNER, null) == graph.signedIn?.owner

    init {
        context.getSystemService(NotificationManager::class.java).createNotificationChannels(
            CHANNELS.map { (id, name) -> NotificationChannel(id, context.text(name), NotificationManager.IMPORTANCE_DEFAULT) },
        )
    }

    /** Tells the server where to reach this device. */
    suspend fun turnOn() {
        val token = source?.token() ?: throw IOException("no push token")
        val language = context.resources.configuration.locales[0].language
        val device = graph.api.notifications.registerPushDevice(PushDeviceInput(PushPlatform.ANDROID, token, language))
        prefs.edit().putString(DEVICE, device.id).putString(OWNER, graph.signedIn?.owner).apply()
    }

    suspend fun turnOff() {
        prefs.getString(DEVICE, null)?.let { graph.api.notifications.deletePushDevice(it) }
        signedOut()
    }

    /** The server dropped the device with its session. */
    fun signedOut() {
        if (prefs.getString(DEVICE, null) == null) return
        prefs.edit().remove(DEVICE).remove(OWNER).apply()
        source?.forget()
    }

    /** The address changed: the server is told, now or when the app next opens. */
    fun renewed() {
        if (on && graph.signedIn != null) graph.scope.launch {
            try {
                turnOn()
            } catch (_: IOException) {
                // Said again at the next start.
            }
        }
    }

    fun show(event: String, id: String, title: String, body: String) {
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED && android.os.Build.VERSION.SDK_INT >= 33) return
        val open = PendingIntent.getActivity(context, id.hashCode(), Intent(context, MainActivity::class.java).putExtra(Opened.EXTRA, event), PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
        val notification = NotificationCompat.Builder(context, channel(event)).setSmallIcon(R.drawable.ic_home_filled).setContentTitle(title).setContentText(body)
            .setStyle(NotificationCompat.BigTextStyle().bigText(body)).setVisibility(NotificationCompat.VISIBILITY_PRIVATE).setAutoCancel(true).setContentIntent(open).build()
        // The same tag as the system's own notification: one said twice is shown once.
        NotificationManagerCompat.from(context).notify(id, 0, notification)
    }

    companion object {
        private const val DEVICE = "device"
        private const val OWNER = "owner"
        private val CHANNELS = listOf("due" to R.string.m_push_due, "caps" to R.string.m_push_caps, "banks" to R.string.m_push_banks, "other" to R.string.m_push_other)

        private fun channel(event: String) = when {
            event.startsWith("due_item") -> "due"
            event.startsWith("cap") || event == "coherence_alert" -> "caps"
            event.startsWith("connection") -> "banks"
            else -> "other"
        }
    }
}
