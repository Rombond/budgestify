package com.brebond.budgestify.session

import com.brebond.budgestify.api.models.AppLoginRequest
import com.brebond.budgestify.api.models.AppOidcRequest
import com.brebond.budgestify.api.models.AppRegisterRequest
import com.brebond.budgestify.api.models.AppSession
import com.brebond.budgestify.api.models.AuthProviders
import com.brebond.budgestify.api.models.User
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import okhttp3.OkHttpClient
import java.io.IOException

/** Small secrets, kept encrypted by the device. */
interface SecretStore {
    fun read(key: String): String?
    fun write(key: String, value: String)
    fun remove(key: String)
}

sealed interface Session {
    /** No server chosen yet. */
    data object NoServer : Session
    /** [expired]: the server ended the session, the User did not. */
    data class SignedOut(val serverUrl: String, val expired: Boolean = false) : Session
    data class SignedIn(val serverUrl: String, val user: User) : Session {
        /** Whose entries are waiting to be sent: a User of a server. */
        val owner get() = "${user.id}@$serverUrl"
    }
}

data class ServerInfo(val serverUrl: String, val version: String, val providers: AuthProviders)

/** The App session of this device (ADR 0023): which server, who, and the token. */
class SessionManager(
    private val secrets: SecretStore,
    private val http: OkHttpClient,
    private val saved: SavedAnswers,
    private val deviceName: String,
) {
    @Volatile private var token: String? = secrets.read(TOKEN)
    private val current = MutableStateFlow(restore())
    val session: StateFlow<Session> = current.asStateFlow()

    /** The client of the chosen server, with this device's token once signed in. */
    @Volatile var api: Api? = secrets.read(SERVER)?.let(::apiFor)
        private set

    private fun restore(): Session {
        val server = secrets.read(SERVER) ?: return Session.NoServer
        val user = secrets.read(USER)?.let { runCatching { Api.json.decodeFromString<User>(it) }.getOrNull() }
        return if (token != null && user != null) Session.SignedIn(server, user) else Session.SignedOut(server)
    }

    private fun apiFor(serverUrl: String) = Api(serverUrl, http, { token }, saved, ::endedByServer)

    /** Checks that Budgestify answers at a typed address. Nothing is kept until [choose]. */
    suspend fun find(address: String): ServerInfo {
        val url = normalise(address) ?: throw UnreachableException("not an address")
        val api = Api(url, http, { null })
        return ServerInfo(url, api.system.getHealth().version, api.auth.getAuthProviders())
    }

    fun choose(server: ServerInfo) {
        secrets.write(SERVER, server.serverUrl)
        api = apiFor(server.serverUrl)
        current.value = Session.SignedOut(server.serverUrl)
    }

    fun changeServer() {
        forget()
        secrets.remove(SERVER)
        api = null
        current.value = Session.NoServer
    }

    suspend fun login(login: String, password: String) = start { it.auth.appLogin(AppLoginRequest(login, password, deviceName)) }

    suspend fun register(login: String, displayName: String, password: String, locale: String, invitation: String?) =
        start { it.auth.appRegister(AppRegisterRequest(login, displayName, password, deviceName, locale, invitation)) }

    /** The page to open in the login browser. The verifier is kept: the app may be stopped meanwhile. */
    fun oidcUrl(): String {
        val verifier = Pkce.verifier()
        secrets.write(VERIFIER, verifier)
        return "${checkNotNull(api).serverUrl}/api/v1/auth/oidc/login?appChallenge=${Pkce.challenge(verifier)}"
    }

    /** Finishes the login with the code of `budgestify://auth?code=…`. A code this app did not ask for is ignored. */
    suspend fun finishOidc(code: String) {
        val verifier = secrets.read(VERIFIER) ?: return
        secrets.remove(VERIFIER)
        start { it.auth.appOidcLogin(AppOidcRequest(code, verifier, deviceName)) }
    }

    private suspend fun start(answer: suspend (Api) -> AppSession) {
        val api = checkNotNull(api)
        val session = answer(api)
        synchronized(this) {
            // Those of the token before can never be read again.
            saved.clear()
            secrets.write(TOKEN, session.token)
            token = session.token
            keep(session.user)
            current.value = Session.SignedIn(api.serverUrl, session.user)
        }
    }

    /** The User changed (name, language, currency). */
    fun update(user: User) {
        val signedIn = current.value as? Session.SignedIn ?: return
        keep(user)
        current.value = signedIn.copy(user = user)
    }

    private fun keep(user: User) = secrets.write(USER, Api.json.encodeToString(user))

    /** Ends the session here at once, [then] tells the server: it may take long not to answer. */
    suspend fun logout(then: () -> Unit = {}) {
        val server = api?.serverUrl ?: return
        val ended = token
        forget()
        current.value = Session.SignedOut(server)
        then()
        try {
            if (ended != null) Api(server, http, { ended }).auth.logout()
        } catch (_: IOException) {
            // It stays in the User's list of sessions, where it can be ended, and expires by itself.
        }
    }

    /**
     * A 401: the session was maybe ended from the web because this device is lost, so what it read goes with the token.
     * Only for the token refused: a newer one and its answers are left alone. Entries waiting to be sent stay.
     */
    private fun endedByServer(refused: String) {
        val api = api ?: return
        synchronized(this) {
            if (token != refused) return
            forget()
            current.value = Session.SignedOut(api.serverUrl, expired = true)
        }
    }

    private fun forget() {
        token = null
        listOf(TOKEN, USER, VERIFIER).forEach(secrets::remove)
        saved.clear()
    }

    companion object {
        private const val SERVER = "server"
        private const val TOKEN = "token"
        private const val USER = "user"
        private const val VERIFIER = "oidcVerifier"

        /** "budget.example.org" is https; a path (/budget) is kept, a trailing slash, /api/v1 or a page copied from the browser is not. */
        internal fun normalise(address: String): String? {
            val text = address.trim().ifEmpty { return null }
            val url = (if ("://" in text) text else "https://$text").toHttpUrlOrNull() ?: return null
            val path = url.encodedPath.trimEnd('/').removeSuffix("/api/v1").removeSuffix("/login").removeSuffix("/register").trimEnd('/')
            return url.newBuilder().username("").password("").query(null).fragment(null).encodedPath("/").build().toString().trimEnd('/') + path
        }
    }
}
