package com.brebond.budgestify

import android.content.Intent
import android.os.Bundle
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveableStateHolder
import androidx.compose.runtime.setValue
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.compose.material3.SnackbarHostState
import com.brebond.budgestify.app.LocalGraph
import com.brebond.budgestify.app.ThemeChoice
import com.brebond.budgestify.session.Session
import com.brebond.budgestify.ui.LocalHideAmounts
import com.brebond.budgestify.ui.LocalOwner
import com.brebond.budgestify.ui.nav.LocalSnackbar
import com.brebond.budgestify.ui.nav.Opened
import com.brebond.budgestify.ui.nav.Shell
import com.brebond.budgestify.ui.start.LockScreen
import com.brebond.budgestify.ui.start.StartFlow
import com.brebond.budgestify.ui.theme.BudgestifyTheme

class MainActivity : ComponentActivity() {
    private val graph get() = (application as BudgestifyApp).graph
    /** The end of an OIDC login, `budgestify://auth?code=…` or `?error=…`, until the start screens take it. */
    private var loginAnswer by mutableStateOf<LoginAnswer?>(null)

    /** What the notification or the widget that opened the app was about, until the app shows it. */
    private var opened by mutableStateOf<String?>(null)

    data class LoginAnswer(val code: String?, val error: String?)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge()
        window.isNavigationBarContrastEnforced = false
        if (savedInstanceState == null) read(intent)
        setShortcuts(this)
        setContent {
            val settings by graph.settings.values.collectAsStateWithLifecycle()
            val session by graph.sessions.session.collectAsStateWithLifecycle()
            val locked by graph.lock.locked.collectAsStateWithLifecycle()
            val dark = when (settings.theme) {
                ThemeChoice.LIGHT -> false
                ThemeChoice.DARK -> true
                ThemeChoice.SYSTEM -> isSystemInDarkTheme()
            }
            LaunchedEffect(dark) { enableEdgeToEdge(barStyle(dark), barStyle(dark)) }
            // The list of recent apps shows no amount once the User asked for privacy.
            LaunchedEffect(settings.lock) {
                if (settings.lock) window.addFlags(WindowManager.LayoutParams.FLAG_SECURE) else window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
            }
            LifecycleStartEffect(Unit) {
                graph.lock.returned(graph.signedIn != null)
                onStopOrDispose { if (!isChangingConfigurations) graph.lock.left() }
            }
            CompositionLocalProvider(
                LocalGraph provides graph,
                LocalHideAmounts provides settings.hideAmounts,
                LocalSnackbar provides remember { SnackbarHostState() },
            ) {
                BudgestifyTheme(dark, settings.dynamicColor) {
                    // Locking takes the app off the screen but keeps where it was, a half-typed form included.
                    val kept = rememberSaveableStateHolder()
                    when {
                        session !is Session.SignedIn -> StartFlow(session, loginAnswer) { loginAnswer = null }
                        locked -> LockScreen()
                        else -> {
                            val owner = (session as Session.SignedIn).owner
                            kept.SaveableStateProvider(owner) { CompositionLocalProvider(LocalOwner provides owner) { Shell(opened) { opened = null } } }
                        }
                    }
                }
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        read(intent)
    }

    private fun read(intent: Intent) {
        // From the list of recent apps the intent is the old one, already followed.
        if (intent.flags and Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY == 0) intent.getStringExtra(Opened.EXTRA)?.let { opened = it }
        val uri = intent.data?.takeIf { it.scheme == "budgestify" && it.host == "auth" } ?: return
        loginAnswer = LoginAnswer(uri.getQueryParameter("code"), uri.getQueryParameter("error"))
    }

    private fun barStyle(dark: Boolean) = if (dark) {
        androidx.activity.SystemBarStyle.dark(android.graphics.Color.TRANSPARENT)
    } else {
        androidx.activity.SystemBarStyle.light(android.graphics.Color.TRANSPARENT, android.graphics.Color.TRANSPARENT)
    }
}
