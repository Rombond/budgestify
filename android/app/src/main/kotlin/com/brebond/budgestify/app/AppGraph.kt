package com.brebond.budgestify.app

import android.content.Context
import android.os.Build
import android.provider.Settings
import androidx.compose.runtime.Composable
import androidx.compose.runtime.staticCompositionLocalOf
import com.brebond.budgestify.offline.Outbox
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.session.SavedAnswers
import com.brebond.budgestify.session.Session
import com.brebond.budgestify.session.SessionManager
import com.brebond.budgestify.push.Push
import com.brebond.budgestify.widgets.refreshWidgets
import com.brebond.budgestify.widgets.showWidgetPreviews
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import okhttp3.OkHttpClient
import java.time.Duration

/** The app's long-lived objects, made once by [BudgestifyApp]. */
class AppGraph(context: Context) {
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    val settings = AppSettings(context)
    val savedAnswers = SavedAnswers(context.noBackupFilesDir.resolve("answers"))
    // The server may take 50 s to read a bank before it answers.
    private val http = OkHttpClient.Builder().connectTimeout(Duration.ofSeconds(10)).readTimeout(Duration.ofSeconds(65)).build()
    val sessions = SessionManager(KeystoreSecrets(context), http, savedAnswers, deviceName(context))
    val outbox = Outbox(context.noBackupFilesDir.resolve("outbox.json"), CoroutineScope(SupervisorJob() + Dispatchers.IO))
    val lock = AppLock(settings)
    val push = Push(context, this)

    private val revision = MutableStateFlow(0)
    /** Goes up after every change made in the app, so what is on screen is read again. */
    val changes: StateFlow<Int> = revision.asStateFlow()
    fun changed() = revision.update { it + 1 }

    /** The client of the chosen server. Screens only exist once there is one. */
    val api: Api get() = checkNotNull(sessions.api) { "no server chosen" }
    val signedIn: Session.SignedIn? get() = sessions.session.value as? Session.SignedIn

    init {
        scope.launch { showWidgetPreviews(context) }
        // The widgets follow what is changed here, what they hide, and who is signed in.
        scope.launch {
            combine(changes, settings.values, sessions.session) { _, _, _ -> }.drop(1).collectLatest {
                delay(2_000)
                refreshWidgets(context)
            }
        }
    }

    /** Sends what was typed offline by whoever is signed in. */
    suspend fun sendWaiting(): Outbox.Sent {
        val owner = signedIn?.owner ?: return Outbox.Sent.SIGNED_OUT
        if (outbox.entries(owner).first().none { it.refusal == null }) return Outbox.Sent.ALL
        return outbox.send(owner, api).also { changed() }
    }

    private fun deviceName(context: Context): String {
        val given = Settings.Global.getString(context.contentResolver, Settings.Global.DEVICE_NAME)
        return (given?.takeIf { it.isNotBlank() } ?: "${Build.MANUFACTURER.replaceFirstChar(Char::titlecase)} ${Build.MODEL}").take(100)
    }
}

val LocalGraph = staticCompositionLocalOf<AppGraph> { error("no app graph") }

@Composable fun graph(): AppGraph = LocalGraph.current
