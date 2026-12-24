package com.brebond.budgestify.offline

import com.brebond.budgestify.api.models.TransactionInput
import com.brebond.budgestify.api.models.TransferInput
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.session.json
import com.brebond.budgestify.session.refusal
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runTest
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.SocketEffect
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class OutboxTest {
    @get:Rule val folder = TemporaryFolder()
    private val server = MockWebServer()
    private val api by lazy { Api(server.url("/").toString().trimEnd('/'), OkHttpClient.Builder().retryOnConnectionFailure(false).build(), { "token" }) }
    private var writing: Job? = null

    @Before fun start() = server.start()
    @After fun stop() = server.close()

    private val me = "u1@https://budget.exemple.org"
    private fun coffee(cents: Long = -580) = TransactionInput("a1", Money(cents, "CAD"), "2026-12-22", description = "Café du Coin")
    private val recorded = json(
        """{"id":"t1","accountId":"a1","amount":{"minor":"-580","currency":"CAD"},"date":"2026-12-22","description":"Café du Coin","shared":false,
           "note":"","tags":[],"createdAt":"2026-12-22T12:00:00Z","updatedAt":"2026-12-22T12:00:00Z"}""", 201,
    )
    private val noAnswer = MockResponse.Builder().onResponseStart(SocketEffect.CloseSocket()).build()

    /** The outbox as a new process finds it: the file, nothing in memory. */
    private suspend fun TestScope.outbox(): Outbox {
        writing?.cancelAndJoin()
        val job = Job()
        writing = job
        return Outbox(folder.root.resolve("outbox.json"), CoroutineScope(backgroundScope.coroutineContext + job))
    }

    private suspend fun Outbox.waiting(owner: String = me) = entries(owner).first()
    private fun sentKey() = server.takeRequest().headers["Idempotency-Key"]

    @Test fun `sends the same key until an answer comes, even after the app stopped`() = runTest {
        val key = outbox().add(me, coffee()).key
        server.enqueue(noAnswer)
        assertEquals(Outbox.Sent.LATER, outbox().send(me, api))
        server.enqueue(json("""{"code":"internal","message":"x"}""", 500))
        assertEquals(Outbox.Sent.LATER, outbox().send(me, api))
        server.enqueue(recorded)
        val last = outbox()
        assertEquals(Outbox.Sent.ALL, last.send(me, api))
        assertEquals(listOf(key, key, key), List(3) { sentKey() })
        assertEquals(emptyList<WaitingEntry>(), last.waiting())
    }

    @Test fun `gives two identical entries two keys and sends them in order`() = runTest {
        val outbox = outbox()
        val first = outbox.add(me, coffee())
        val second = outbox.add(me, coffee())
        assertNotEquals(first.key, second.key)
        repeat(2) { server.enqueue(recorded) }
        outbox.send(me, api)
        assertEquals(listOf(first.key, second.key), List(2) { sentKey() })
    }

    @Test fun `two sends at the same time send once`() = runTest {
        val outbox = outbox()
        outbox.add(me, coffee())
        repeat(2) { server.enqueue(recorded) }
        coroutineScope { List(2) { async { outbox.send(me, api) } }.awaitAll() }
        assertEquals(1, server.requestCount)
    }

    @Test fun `an ended session loses nothing`() = runTest {
        val outbox = outbox()
        outbox.add(me, coffee())
        server.enqueue(refusal(401, "unauthorized"))
        assertEquals(Outbox.Sent.SIGNED_OUT, outbox.send(me, api))
        assertFalse(outbox.waiting().single().maybeRecorded)
    }

    @Test fun `never sends another User's entries`() = runTest {
        val outbox = outbox()
        outbox.add("u2@https://budget.exemple.org", coffee())
        assertEquals(Outbox.Sent.ALL, outbox.send(me, api))
        assertEquals(0, server.requestCount)
        assertEquals(1, outbox.waiting("u2@https://budget.exemple.org").size)
    }

    @Test fun `drops an entry recorded then deleted`() = runTest {
        val outbox = outbox()
        outbox.add(me, coffee())
        server.enqueue(refusal(409, "already_recorded"))
        assertEquals(Outbox.Sent.ALL, outbox.send(me, api))
        assertTrue(outbox.waiting().isEmpty())
    }

    @Test fun `keeps a refused entry aside, and sends it with the same key once corrected`() = runTest {
        val outbox = outbox()
        val key = outbox.add(me, coffee()).key
        val transfer = outbox.add(me, TransferInput("a1", "a2", Money(5000, "CAD"), "2026-12-22"))
        server.enqueue(refusal(400, "currency_mismatch"))
        server.enqueue(refusal(429, "rate_limited"))
        assertEquals(Outbox.Sent.LATER, outbox.send(me, api))
        assertEquals("currency_mismatch", outbox.waiting().first { it.key == key }.refusal)

        assertTrue(outbox.edit(key, transaction = coffee(-600)))
        server.enqueue(recorded)
        server.enqueue(refusal(404, "not_found"))
        assertEquals(Outbox.Sent.ALL, outbox.send(me, api))
        assertEquals(listOf(key, transfer.key, key, transfer.key), List(4) { sentKey() })
        assertEquals("not_found", outbox.waiting().single().refusal)
        outbox.delete(transfer.key)
        assertTrue(outbox.waiting().isEmpty())
    }

    @Test fun `an entry the server may have cannot change before it answers`() = runTest {
        val outbox = outbox()
        val key = outbox.add(me, coffee()).key
        assertTrue(outbox.edit(key, transaction = coffee(-590)))
        server.enqueue(noAnswer)
        outbox.send(me, api)
        assertFalse(outbox.edit(key, transaction = coffee(-600)))
        assertEquals(coffee(-590), outbox.waiting().single().transaction)
    }

    @Test fun `a signed-out answer after a lost one still counts as maybe recorded`() = runTest {
        val outbox = outbox()
        outbox.add(me, coffee())
        server.enqueue(noAnswer)
        outbox.send(me, api)
        server.enqueue(refusal(401, "unauthorized"))
        outbox.send(me, api)
        assertTrue(outbox.waiting().single().maybeRecorded)
    }

    @Test fun `an entry is kept when a web page answers, and done when the server's answer cannot be read`() = runTest {
        val outbox = outbox()
        outbox.add(me, coffee())
        server.enqueue(MockResponse.Builder().code(200).addHeader("Content-Type", "text/html").body("<html></html>").build())
        assertEquals(Outbox.Sent.LATER, outbox.send(me, api))
        assertEquals(1, outbox.waiting().size)
        // A newer server: it recorded the entry, in words this version does not know.
        server.enqueue(json("""{"id":"t1","amount":"new shape"}""", 201))
        assertEquals(Outbox.Sent.ALL, outbox.send(me, api))
        assertEquals(emptyList<WaitingEntry>(), outbox.waiting())
    }

    @Test fun `a form saved again after the app was stopped is still one entry`() = runTest {
        val key = outbox().add(me, coffee(), "form-1").key
        assertEquals("form-1", key)
        server.enqueue(noAnswer)
        outbox().send(me, api)
        val again = outbox()
        assertTrue("nothing changed: it can be sent as it is", again.edit(key, transaction = coffee()))
        again.add(me, coffee(), key)
        assertEquals(1, again.waiting().size)
        assertTrue(again.waiting().single().maybeRecorded)
    }

    @Test fun `stops when someone else signs in meanwhile`() = runTest {
        val outbox = outbox()
        repeat(2) { outbox.add(me, coffee()) }
        server.enqueue(recorded)
        assertEquals(Outbox.Sent.SIGNED_OUT, outbox.send(me, api) { server.requestCount == 0 })
        assertEquals(1, outbox.waiting().size)
        assertFalse(outbox.waiting().single().maybeRecorded)
    }

    @Test fun `a file that cannot be read is set aside`() = runTest {
        val file = folder.root.resolve("outbox.json")
        file.writeText("not the entries")
        val outbox = outbox()
        assertEquals(emptyList<WaitingEntry>(), outbox.waiting())
        outbox.add(me, coffee())
        assertEquals(1, outbox().waiting().size)
        assertEquals("not the entries", folder.root.resolve("outbox.json.unreadable").readText())
    }
}
