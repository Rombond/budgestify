package com.brebond.budgestify.ui.start

import android.app.Activity
import android.net.Uri
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.autofill.ContentType
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentType
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import com.brebond.budgestify.MainActivity
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.AuthProviders
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.session.ServerInfo
import com.brebond.budgestify.session.Session
import com.brebond.budgestify.session.UnreachableException
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.HouseScene
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.refusal
import com.brebond.budgestify.ui.text
import java.io.IOException
import java.net.UnknownServiceException
import java.security.cert.CertificateException
import javax.net.ssl.SSLException
import javax.net.ssl.SSLPeerUnverifiedException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private enum class Step { MAIN, REGISTER }

/** From the first launch to a session: the server, then a login or an invitation. */
@Composable
fun StartFlow(session: Session, answer: MainActivity.LoginAnswer?, onAnswerUsed: () -> Unit) {
    var step by rememberSaveable { mutableStateOf(Step.MAIN) }
    BackHandler(step == Step.REGISTER) { step = Step.MAIN }
    Surface(Modifier.fillMaxSize(), color = MaterialTheme.colorScheme.background) {
        when {
            step == Step.REGISTER -> RegisterScreen(session) { step = Step.MAIN }
            session is Session.SignedOut -> LoginScreen(session, answer, onAnswerUsed) { step = Step.REGISTER }
            else -> ServerScreen { step = Step.REGISTER }
        }
    }
}

/** A page of the start: centred, scrolls when the keyboard or a large text leaves no room, its actions at the bottom. */
@Composable
private fun StartPage(actions: @Composable ColumnScope.() -> Unit, content: @Composable ColumnScope.() -> Unit) {
    Box(Modifier.fillMaxSize().safeDrawingPadding().imePadding(), Alignment.TopCenter) {
        Column(Modifier.widthIn(max = 480.dp).fillMaxSize().padding(horizontal = 16.dp)) {
            Column(Modifier.weight(1f).verticalScroll(rememberScrollState()), horizontalAlignment = Alignment.CenterHorizontally, content = content)
            Column(Modifier.fillMaxWidth().padding(vertical = 16.dp), Arrangement.spacedBy(8.dp), Alignment.CenterHorizontally, actions)
        }
    }
}

@Composable
private fun Title(title: String, body: String) {
    Text(title, Modifier.semantics { heading() }, style = MaterialTheme.typography.headlineMedium, textAlign = TextAlign.Center)
    Spacer(Modifier.height(8.dp))
    Text(body, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
}

@Composable
private fun Emblem(@DrawableRes icon: Int = R.drawable.ic_home) {
    Box(Modifier.size(80.dp).clip(RoundedCornerShape(22.dp)).background(MaterialTheme.colorScheme.primary), Alignment.Center) {
        Icon(painterResource(icon), null, Modifier.size(44.dp), tint = MaterialTheme.colorScheme.onPrimary)
    }
}

/** Why it did not work, read aloud when it appears. */
@Composable
private fun Problem(message: Int?) {
    if (message != null) {
        Text(text(message), Modifier.fillMaxWidth().padding(8.dp).semantics { liveRegion = LiveRegionMode.Polite }, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
    }
}

/** Runs one request at a time and keeps what went wrong. */
private class Attempt(private val run: (suspend () -> Unit) -> Unit) {
    var busy by mutableStateOf(false)
    var problem by mutableStateOf<Int?>(null)

    operator fun invoke(block: suspend () -> Unit) {
        if (busy) return
        busy = true
        problem = null
        run {
            try {
                block()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                problem = e.explanation()
            } finally {
                busy = false
            }
        }
    }
}

@Composable
private fun rememberAttempt(): Attempt {
    val scope = rememberCoroutineScope()
    return remember { Attempt { block -> scope.launch { block() } } }
}

@Composable
private fun ServerScreen(onInvitation: () -> Unit) {
    val sessions = graph().sessions
    var address by rememberSaveable { mutableStateOf("") }
    var found by remember { mutableStateOf<ServerInfo?>(null) }
    var problem by remember { mutableStateOf<Int?>(null) }
    // Looks as soon as the typing stops, so "Continuer" never leads nowhere.
    var tries by remember { mutableIntStateOf(0) }
    LaunchedEffect(address, tries) {
        found = null
        problem = null
        if (address.isBlank()) return@LaunchedEffect
        delay(600)
        try {
            found = sessions.find(address)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            problem = e.whyNotFound()
        }
    }
    // Above the keyboard only the line typed in is sure to be seen: what is said under it has to be too.
    val whole = remember { BringIntoViewRequester() }
    LaunchedEffect(problem, found) {
        withFrameNanos {}
        whole.bringIntoView()
    }
    StartPage(actions = {
        MainButton(text(R.string.m_start_continue), { found?.let(sessions::choose) }, enabled = found != null)
        TextButton({ found?.let(sessions::choose); onInvitation() }, Modifier.heightIn(min = 48.dp)) { Text(text(R.string.m_start_invitation)) }
    }) {
        Spacer(Modifier.height(8.dp))
        HouseScene(Modifier.fillMaxWidth().height(248.dp).clip(RoundedCornerShape(30.dp)))
        Spacer(Modifier.height(32.dp))
        Title(text(R.string.m_start_title), text(R.string.m_start_body))
        Spacer(Modifier.height(24.dp))
        OutlinedTextField(
            address, { address = it }, Modifier.fillMaxWidth().bringIntoViewRequester(whole),
            label = { Text(text(R.string.m_start_address)) },
            placeholder = { Text("budget.example.org") },
            leadingIcon = { Icon(painterResource(R.drawable.ic_dns), null) },
            trailingIcon = {
                if (found != null) Icon(painterResource(R.drawable.ic_check_circle), null, tint = MaterialTheme.colorScheme.primary)
                else if (problem != null) ActionIcon(R.drawable.ic_refresh, text(R.string.error_retry)) { tries++ }
                else if (address.isNotBlank()) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
            },
            supportingText = {
                val message = problem?.let { text(it) } ?: found?.let { text(R.string.m_start_found, "version" to it.version) }
                if (message != null) Text(message, Modifier.semantics { liveRegion = LiveRegionMode.Polite })
            },
            isError = problem != null, singleLine = true, shape = RoundedCornerShape(16.dp),
            keyboardOptions = KeyboardOptions(KeyboardCapitalization.None, autoCorrectEnabled = false, keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
            keyboardActions = KeyboardActions { found?.let(sessions::choose) ?: tries++ },
        )
    }
}

/** What to put right for the server to be found. Another program than Budgestify can answer anything. */
@StringRes
private fun Exception.whyNotFound(): Int = when (this) {
    is UnreachableException -> R.string.m_start_notFound
    // Plain HTTP, that Android refuses, then a server that does not speak TLS.
    is UnknownServiceException -> R.string.m_start_https
    is SSLException -> if (this is SSLPeerUnverifiedException || generateSequence<Throwable>(this) { it.cause }.any { it is CertificateException }) R.string.m_start_certificate else R.string.m_start_https
    is IOException -> R.string.m_start_noAnswer
    else -> R.string.m_start_notFound
}

@Composable
private fun Field(
    label: String, value: String, onChange: (String) -> Unit, type: ContentType?,
    secret: Boolean = false, last: Boolean = false, hint: String? = null, words: Boolean = false, onDone: () -> Unit = {},
) {
    var shown by rememberSaveable { mutableStateOf(false) }
    OutlinedTextField(
        value, onChange, Modifier.fillMaxWidth().semantics { type?.let { contentType = it } },
        label = { Text(label) },
        supportingText = hint?.let { { Text(it) } },
        visualTransformation = if (secret && !shown) PasswordVisualTransformation() else VisualTransformation.None,
        trailingIcon = if (!secret) null else ({
            IconButton({ shown = !shown }) {
                Icon(painterResource(if (shown) R.drawable.ic_visibility_off else R.drawable.ic_visibility), text(if (shown) R.string.m_password_hide else R.string.m_password_show))
            }
        }),
        singleLine = true, shape = RoundedCornerShape(16.dp),
        keyboardOptions = KeyboardOptions(
            if (words) KeyboardCapitalization.Words else KeyboardCapitalization.None, autoCorrectEnabled = words,
            keyboardType = if (secret) KeyboardType.Password else KeyboardType.Text, imeAction = if (last) ImeAction.Go else ImeAction.Next,
        ),
        keyboardActions = KeyboardActions(onGo = { onDone() }),
    )
}

/** How people sign in on this server. Asked until it says: SSO may be the only way in. */
@Composable
private fun providers(serverUrl: String): AuthProviders? {
    val api = graph().api
    var providers by remember(serverUrl) { mutableStateOf<AuthProviders?>(null) }
    LaunchedEffect(serverUrl) {
        while (providers == null) {
            try {
                providers = api.auth.getAuthProviders()
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                delay(5_000)
            }
        }
    }
    return providers
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun LoginScreen(session: Session.SignedOut, answer: MainActivity.LoginAnswer?, onAnswerUsed: () -> Unit, onRegister: () -> Unit) {
    val sessions = graph().sessions
    val context = LocalContext.current
    val attempt = rememberAttempt()
    val providers = providers(session.serverUrl)
    var login by rememberSaveable { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    val submit = { if (login.isNotBlank() && password.isNotEmpty()) attempt { sessions.login(login.trim(), password) } }

    LaunchedEffect(answer) {
        if (answer == null) return@LaunchedEffect
        onAnswerUsed()
        if (answer.code != null) attempt { sessions.finishOidc(answer.code) } else attempt.problem = refusal(answer.error.orEmpty())
    }
    // While typing on a low screen, what was refused and the button would be under the keyboard: they take the place of the links.
    val typing = WindowInsets.isImeVisible
    val signIn = @Composable {
        Problem(attempt.problem)
        if (providers?.password != false) MainButton(text(R.string.auth_login_submit), submit, enabled = !attempt.busy && login.isNotBlank() && password.isNotEmpty())
    }
    StartPage(actions = {
        if (typing) return@StartPage signIn()
        if (providers?.setupRequired == true) TextButton(onRegister, Modifier.heightIn(min = 48.dp)) { Text(text(R.string.auth_setup_submit)) }
        else TextButton(onRegister, Modifier.heightIn(min = 48.dp)) { Text(text(R.string.m_start_invitation)) }
        TextButton(sessions::changeServer, Modifier.heightIn(min = 48.dp)) { Text(text(R.string.m_login_changeServer)) }
    }) {
        Spacer(Modifier.height(56.dp))
        Emblem()
        Spacer(Modifier.height(24.dp))
        Title(text(R.string.auth_login_title), session.serverUrl.substringAfter("://"))
        Spacer(Modifier.height(24.dp))
        if (session.expired) Problem(R.string.error_unauthorized)
        if (providers?.password != false) {
            Field(text(R.string.auth_field_login), login, { login = it }, ContentType.Username)
            Spacer(Modifier.height(8.dp))
            Field(text(R.string.auth_field_password), password, { password = it }, ContentType.Password, secret = true, last = true, onDone = submit)
        }
        Spacer(Modifier.height(16.dp))
        if (!typing) signIn()
        if (providers?.oidc == true) {
            Spacer(Modifier.height(8.dp))
            OutlinedButton({ CustomTabsIntent.Builder().build().launchUrl(context, sessions.oidcUrl().toUri()) }, Modifier.fillMaxWidth().heightIn(min = 56.dp), enabled = !attempt.busy) {
                Text(text(R.string.m_login_sso), style = MaterialTheme.typography.titleMedium)
            }
        }
        Spacer(Modifier.height(16.dp))
    }
}

/** An invitation as it was given: a [link], which says its server too, or its [code] alone. */
private class Invited(val code: String, val link: Uri?)

private fun invitation(typed: String): Invited? {
    val text = typed.trim()
    if ("://" !in text && '?' !in text) return Invited(text, null)
    val link = (if ("://" in text) text else "https://$text").toUri()
    return link.getQueryParameter("invite")?.takeIf { it.isNotEmpty() }?.let { Invited(it, link) }
}

@Composable
private fun RegisterScreen(session: Session, onBack: () -> Unit) {
    val server = (session as? Session.SignedOut)?.serverUrl
    val sessions = graph().sessions
    val attempt = rememberAttempt()
    val first = server != null && providers(server)?.setupRequired == true
    val language = locale().language
    var invitation by rememberSaveable { mutableStateOf("") }
    var login by rememberSaveable { mutableStateOf("") }
    var name by rememberSaveable { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    val ready = login.isNotBlank() && name.isNotBlank() && password.length >= 8 && (first || invitation.isNotBlank())
    val invited = invitation(invitation)
    val submit = {
        if (ready && !first && (invited == null || invited.link == null && server == null)) attempt.problem = R.string.m_register_notLink
        else if (ready) attempt {
            if (!first && invited?.link != null) {
                val found = try {
                    sessions.find(invited.link.toString())
                } catch (e: IOException) {
                    attempt.problem = e.whyNotFound()
                    return@attempt
                }
                if (found.serverUrl != server) sessions.choose(found)
            }
            sessions.register(login.trim(), name.trim(), password, language, if (first) null else invited?.code)
        }
    }
    StartPage(actions = {
        // By the button: in the page it would be hidden under the keyboard.
        Problem(attempt.problem)
        MainButton(text(R.string.auth_register_submit), submit, enabled = ready && !attempt.busy)
    }) {
        IconButton(onBack, Modifier.align(Alignment.Start)) { Icon(painterResource(R.drawable.ic_arrow_back), text(R.string.m_back)) }
        Spacer(Modifier.height(8.dp))
        Emblem(R.drawable.ic_group)
        Spacer(Modifier.height(24.dp))
        Title(text(if (first) R.string.auth_setup_title else R.string.auth_register_title), text(if (first) R.string.auth_setup_subtitle else R.string.auth_register_subtitle))
        Spacer(Modifier.height(24.dp))
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (!first) Field(text(R.string.m_register_link), invitation, { invitation = it; attempt.problem = null }, null, hint = invited?.link?.host ?: text(R.string.m_register_linkHint))
            Field(text(R.string.auth_field_login), login, { login = it }, ContentType.NewUsername)
            Field(text(R.string.auth_field_displayName), name, { name = it }, ContentType.PersonFullName, words = true)
            Field(text(R.string.auth_field_password), password, { password = it }, ContentType.NewPassword, secret = true, last = true, hint = text(R.string.auth_field_passwordHint), onDone = submit)
        }
    }
}

/** Covers the app until the device recognises the User. */
@Composable
fun LockScreen() {
    val lock = graph().lock
    val activity: Activity? = LocalActivity.current
    val unlock = { activity?.let(lock::unlock); Unit }
    val graph = graph()
    // The device's own code was removed: nothing can unlock any more, only the password proves who this is.
    val stuck = activity != null && !lock.available(activity)
    val signInAgain: () -> Unit = {
        graph.push.signedOut()
        graph.scope.launch {
            graph.sessions.logout(then = lock::off)
        }
    }
    LaunchedEffect(Unit) { if (!stuck) unlock() }
    Surface(Modifier.fillMaxSize(), color = MaterialTheme.colorScheme.background) {
        StartPage(actions = { if (stuck) MainButton(text(R.string.m_lock_signIn), signInAgain) else MainButton(text(R.string.m_lock_unlock), unlock) }) {
            Spacer(Modifier.height(160.dp))
            Emblem()
            Spacer(Modifier.height(24.dp))
            Title(text(R.string.m_lock_title), text(if (stuck) R.string.m_lock_noCode else R.string.m_lock_body))
            Spacer(Modifier.height(48.dp))
            Box(Modifier.size(88.dp).clip(RoundedCornerShape(28.dp)).background(MaterialTheme.colorScheme.primaryContainer), Alignment.Center) {
                Icon(painterResource(R.drawable.ic_fingerprint), null, Modifier.size(44.dp), tint = MaterialTheme.colorScheme.onPrimaryContainer)
            }
        }
    }
}
