package com.brebond.budgestify.app

import com.brebond.budgestify.ui.userZone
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
import com.brebond.budgestify.ui.transactions.Similar
import com.brebond.budgestify.widgets.RefreshWidgets
import com.brebond.budgestify.widgets.refreshWidgets
import com.brebond.budgestify.widgets.showWidgetPreviews
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import okhttp3.OkHttpClient
import java.time.Duration

/** The app's long-lived objects, made once by [BudgestifyApp]. */
class AppGraph(private val context: Context) {
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    val settings = AppSettings(context)
    val savedAnswers = SavedAnswers(context.noBackupFilesDir.resolve("answers"))
    // The server may take 50 s to read a bank before it answers.
    private val http = OkHttpClient.Builder().connectTimeout(Duration.ofSeconds(10)).readTimeout(Duration.ofSeconds(65)).build()
    val sessions = SessionManager(KeystoreSecrets(context), http, savedAnswers, deviceName(context))
    val outbox = Outbox(context.noBackupFilesDir.resolve("outbox.json"), CoroutineScope(SupervisorJob() + Dispatchers.IO))
    val lock = AppLock(settings)

    init { userZone = settings.values.value.zone }
    val push = Push(context, this)

    private val revision = MutableStateFlow(0)
    /** Goes up after every change made in the app, so what is on screen is read again. */
    val changes: StateFlow<Int> = revision.asStateFlow()
    fun changed() = revision.update { it + 1 }

    /** What could be filed like the line filed last, until it is answered: asked over any screen. */
    val similar = MutableStateFlow<Similar?>(null)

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
        // Amounts that must no longer be seen leave the home screen even when the app is closed at once.
        scope.launch {
            combine(settings.values, sessions.session) { values, session -> Triple(values.lock, values.hideAmounts, (session as? Session.SignedIn)?.owner) }
                .distinctUntilChanged().drop(1).collect { RefreshWidgets.now(context) }
        }
        // Whoever signs in has just proved who they are.
        scope.launch { sessions.session.collect { if (it !is Session.SignedIn) lock.open() } }
        // A slow server gives its answers one after the other: read again once for all of them.
        scope.launch {
            savedAnswers.late.collectLatest {
                delay(500)
                changed()
            }
        }
        scope.launch(Dispatchers.IO) { savedAnswers.prune() }
    }

    /** Sends what was typed offline by whoever is signed in; what is left goes in the background, see [SendWaiting]. */
    suspend fun sendWaiting() {
        if (trySending() == Outbox.Sent.LATER) SendWaiting.schedule(context)
    }

    /** Never fails: a full disk or an answer nobody expected leaves the entries for later. */
    suspend fun trySending(): Outbox.Sent = try {
        val owner = signedIn?.owner
        if (owner == null) Outbox.Sent.SIGNED_OUT
        else if (outbox.entries(owner).first().none { it.refusal == null }) Outbox.Sent.ALL
        else send(owner).also { changed() }
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        Outbox.Sent.LATER
    }

    suspend fun send(owner: String) = outbox.send(owner, api) { signedIn?.owner == owner }

    private fun deviceName(context: Context): String {
        val given = Settings.Global.getString(context.contentResolver, Settings.Global.DEVICE_NAME)
        return (given?.takeIf { it.isNotBlank() } ?: "${Build.MANUFACTURER.replaceFirstChar(Char::titlecase)} ${Build.MODEL}").take(100)
    }
}

val LocalGraph = staticCompositionLocalOf<AppGraph> { error("no app graph") }

@Composable fun graph(): AppGraph = LocalGraph.current
