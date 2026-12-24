package com.brebond.budgestify.session

import com.brebond.budgestify.api.models.TransactionInput
import com.brebond.budgestify.money.Money
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.test.runTest
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.io.IOException
import java.time.Clock
import java.time.Duration
import java.util.concurrent.TimeUnit

class MemorySecrets : SecretStore {
    val values = mutableMapOf<String, String>()
    override fun read(key: String) = values[key]
    override fun write(key: String, value: String) { values[key] = value }
    override fun remove(key: String) { values.remove(key) }
}

fun json(body: String, code: Int = 200) = MockResponse.Builder().code(code).addHeader("Content-Type", "application/json").body(body).build()
fun refusal(status: Int, code: String) = json("""{"code":"$code","message":"for the logs"}""", status)

const val USER = """{"id":"u1","login":"camille","displayName":"Camille","locale":"fr","isAdmin":true,"hasPassword":true}"""
const val SESSION = """{"token":"secret-1","user":$USER}"""
const val PROVIDERS = """{"password":true,"oidc":true,"setupRequired":false}"""

class SessionManagerTest {
    @get:Rule val folder = TemporaryFolder()
    private val server = MockWebServer()
    private val secrets = MemorySecrets()

    @Before fun start() = server.start()
    @After fun stop() = server.close()

    private val url get() = server.url("/").toString().trimEnd('/')
    private fun manager() = SessionManager(secrets, OkHttpClient(), SavedAnswers(folder.root.resolve("answers")), "Pixel")

    private suspend fun signedIn(): SessionManager {
        server.enqueue(json("""{"status":"ok","version":"1.0"}"""))
        server.enqueue(json(PROVIDERS))
        server.enqueue(json(SESSION))
        val manager = manager()
        manager.choose(manager.find(url))
        manager.login("camille", "a password")
        repeat(3) { server.takeRequest() }
        return manager
    }

    private suspend fun failure(block: suspend () -> Unit): IOException? = try {
        block()
        null
    } catch (e: IOException) {
        e
    }

    @Test fun `understands a typed address`() {
        assertEquals("https://budget.exemple.org", SessionManager.normalise(" budget.exemple.org "))
        assertEquals("https://exemple.org/budget", SessionManager.normalise("https://exemple.org/budget/api/v1/"))
        assertEquals("http://10.0.2.2:8080", SessionManager.normalise("http://10.0.2.2:8080/"))
        assertEquals("https://exemple.org", SessionManager.normalise("https://me:secret@exemple.org/?a=b#c"))
        assertNull(SessionManager.normalise("  "))
        assertNull(SessionManager.normalise("a b"))
    }

    @Test fun `reads an invitation, its code after a # or, in an older link, after a question mark`() {
        for (mark in listOf("#", "?")) {
            val invitation = Invitation.of(" exemple.org/budget/register${mark}invite=a%2Bb ")!!
            assertEquals("a+b", invitation.code)
            assertEquals("https://exemple.org/budget", SessionManager.normalise(invitation.link.toString()))
            assertNull(Invitation.of("https://exemple.org/register${mark}invite="))
        }
        assertEquals("the-code", Invitation.of("the-code")!!.code)
        assertNull(Invitation.of("the-code")!!.link)
        assertNull(Invitation.of("https://exemple.org/register"))
    }

    @Test fun `logs in, sends the token, and finds the session again`() = runTest {
        val manager = signedIn()
        assertEquals("Camille", (manager.session.value as Session.SignedIn).user.displayName)

        server.enqueue(json(USER))
        val again = manager()
        assertTrue(again.session.value is Session.SignedIn)
        again.api!!.auth.getMe()
        assertEquals("Bearer secret-1", server.takeRequest().headers["Authorization"])
    }

    @Test fun `a refused login says why and keeps nothing`() = runTest {
        server.enqueue(json("""{"status":"ok","version":"1.0"}"""))
        server.enqueue(json(PROVIDERS))
        server.enqueue(refusal(401, "invalid_credentials"))
        val manager = manager()
        manager.choose(manager.find(url))
        assertEquals("invalid_credentials", (failure { manager.login("camille", "wrong") } as ApiException).code)
        assertEquals(Session.SignedOut(url), manager.session.value)
        assertNull(secrets.values["token"])
    }

    @Test fun `a page that is not Budgestify is not a server`() = runTest {
        server.enqueue(MockResponse.Builder().code(404).body("<html>").build())
        assertTrue(failure { manager().find(url) } is UnreachableException)
    }

    @Test fun `a 401 goes back to sign-in once, on the same server`() = runTest {
        val manager = signedIn()
        server.enqueue(refusal(401, "unauthorized"))
        assertTrue((failure { manager.api!!.auth.getMe() } as ApiException).isSignedOut)
        assertEquals(Session.SignedOut(url, expired = true), manager.session.value)
        assertNull(secrets.values["token"])
    }

    @Test fun `OIDC proves it is the app that asked, once`() = runTest {
        server.enqueue(json("""{"status":"ok","version":"1.0"}"""))
        server.enqueue(json(PROVIDERS))
        server.enqueue(json(SESSION))
        manager().run { choose(find(url)) }
        repeat(2) { server.takeRequest() }

        val opened = manager().oidcUrl()
        val challenge = opened.substringAfter("$url/api/v1/auth/oidc/login?appChallenge=")
        assertTrue(Regex("[A-Za-z0-9_-]{43}").matches(challenge))

        // The app was stopped while the browser was open.
        val back = manager()
        back.finishOidc("the-code")
        val sent = server.takeRequest().body!!.utf8()
        val verifier = Regex(""""verifier":"([^"]+)"""").find(sent)!!.groupValues[1]
        assertEquals(challenge, Pkce.challenge(verifier))
        assertTrue(""""code":"the-code"""" in sent)
        assertTrue(back.session.value is Session.SignedIn)

        back.finishOidc("a-code-nobody-asked-for")
        assertEquals(3, server.requestCount)
    }

    @Test fun `logout forgets everything even without network`() = runTest {
        val manager = signedIn()
        server.close()
        manager.logout()
        assertEquals(Session.SignedOut(url), manager.session.value)
        assertEquals(setOf("server"), secrets.values.keys)
    }

    @Test fun `leaves absent fields out, the server refuses a null`() = runTest {
        val manager = signedIn()
        server.enqueue(refusal(400, "bad_request"))
        failure { manager.api!!.ledger.createTransaction(TransactionInput("a1", Money(-5800, "CAD"), "2026-12-22"), "0123456789abcdef") }
        val request = server.takeRequest()
        assertEquals("""{"accountId":"a1","amount":{"minor":"-5800","currency":"CAD"},"date":"2026-12-22"}""", request.body!!.utf8())
        assertEquals("0123456789abcdef", request.headers["Idempotency-Key"])
    }

    @Test fun `shows the last answer without network, with its time, and forgets it at logout`() = runTest {
        val answers = SavedAnswers(folder.root.resolve("answers"))
        val manager = SessionManager(secrets, OkHttpClient(), answers, "Pixel").also { it.choose(ServerInfo(url, "1", PROVIDERS.let { Api.json.decodeFromString(it) })) }
        server.enqueue(json(SESSION))
        manager.login("camille", "a password")
        server.enqueue(json(USER))
        manager.api!!.auth.getMe()
        assertNull(answers.offlineSince.value)

        server.close()
        assertEquals("Camille", manager.api!!.auth.getMe().displayName)
        assertNotNull(answers.offlineSince.value)
        assertNotNull(failure { manager.api!!.ledger.listAccounts() })

        manager.logout()
        assertFalse(folder.root.resolve("answers").exists())
    }

    @Test fun `a web page is not an answer, even with a success`() = runTest {
        val manager = signedIn()
        server.enqueue(json("[]"))
        assertEquals(0, manager.api!!.ledger.listAccounts().size)
        server.enqueue(MockResponse.Builder().code(200).addHeader("Content-Type", "text/html; charset=utf-8").body("<html>Sign in to the Wi-Fi</html>").build())
        assertEquals("the last known answer is shown", 0, manager.api!!.ledger.listAccounts().size)
        server.enqueue(MockResponse.Builder().code(200).addHeader("Content-Type", "text/html").body("<html></html>").build())
        assertTrue(failure { manager.api!!.ledger.listHouseholds() } is UnreachableException)
    }

    @Test fun `a session the server ended leaves nothing it read`() = runTest {
        val manager = signedIn()
        val answers = folder.root.resolve("answers")
        server.enqueue(json("[]"))
        manager.api!!.ledger.listAccounts()
        assertEquals(1, answers.list()!!.size)
        server.enqueue(refusal(401, "unauthorized"))
        assertNotNull(failure { manager.api!!.ledger.listAccounts() })
        assertFalse(answers.exists())
        assertEquals(setOf("server"), secrets.values.keys)
    }

    @Test fun `a late refusal of an older token leaves the new session and its answers alone`() = runTest {
        val manager = signedIn()
        val answers = folder.root.resolve("answers")
        server.enqueue(refusal(401, "unauthorized").newBuilder().headersDelay(1, TimeUnit.SECONDS).build())
        val late = async(Dispatchers.IO) { failure { manager.api!!.ledger.listHouseholds() } }
        assertEquals("Bearer secret-1", server.takeRequest().headers["Authorization"])
        server.enqueue(json(SESSION.replace("secret-1", "secret-2")))
        manager.login("camille", "a password")
        server.enqueue(json("[]"))
        manager.api!!.ledger.listAccounts()
        assertTrue((late.await() as ApiException).isSignedOut)
        assertTrue(manager.session.value is Session.SignedIn)
        assertEquals("secret-2", secrets.values["token"])
        assertEquals(1, answers.list()!!.size)
    }

    @Test fun `keeps no answer to what is being typed, and drops the old ones`() = runTest {
        val manager = signedIn()
        val folder = folder.root.resolve("answers")
        server.enqueue(json("""{"alternatives":[],"possibleTransfer":false}"""))
        manager.api!!.rules.suggestCategory("Café du Coin", "a1")
        assertEquals(0, folder.list().orEmpty().size)
        server.enqueue(json("[]"))
        manager.api!!.ledger.listAccounts()
        SavedAnswers(folder).prune()
        assertEquals(1, folder.list()!!.size)
        SavedAnswers(folder, Clock.offset(Clock.systemUTC(), Duration.ofDays(61))).prune()
        assertEquals(0, folder.list()!!.size)
    }
}
