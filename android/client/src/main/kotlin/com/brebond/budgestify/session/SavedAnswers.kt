package com.brebond.budgestify.session

import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import okhttp3.Call
import okhttp3.Interceptor
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import java.io.File
import java.io.IOException
import java.security.MessageDigest
import java.time.Clock
import java.time.Duration
import java.time.Instant
import java.util.concurrent.ExecutionException
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.Future
import java.util.concurrent.FutureTask
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException

/**
 * Keeps the last answer of every read in [directory] and gives it back when the server cannot be reached, or takes longer
 * than [patience], so the app still shows the last known data. [offlineSince] is the time of the oldest one shown, null
 * while the server answers.
 */
class SavedAnswers(private val directory: File, private val clock: Clock = Clock.systemUTC(), private val patience: Duration = Duration.ofSeconds(5)) {
    private val state = MutableStateFlow<Instant?>(null)
    val offlineSince: StateFlow<Instant?> = state.asStateFlow()

    private val lateAnswers = MutableSharedFlow<Unit>(extraBufferCapacity = 1)
    /** An answer came after the last known one was shown, and differs from it: what is on screen is to be read again. */
    val late: SharedFlow<Unit> = lateAnswers.asSharedFlow()

    /** When waiting was too long: the next reads wait less, for a while, a screen makes several. */
    @Volatile private var lostAt: Long? = null
    /** An answer from before a change would undo it on screen: the server is worth waiting for. */
    @Volatile private var changedAt = 0L
    /** Goes up when everything is forgotten: an answer still on its way is not kept after that. */
    @Volatile private var turn = 0

    /** [network] makes the calls that may outlive the one that asked for them, which its own chain cannot. */
    fun over(network: Call.Factory) = Interceptor { chain ->
        if (chain.request().method == "GET") read(chain, network)
        else receive(null, 0, 0) { chain.proceed(chain.request()) }.also { changedAt = clock.millis() }
    }

    private fun read(chain: Interceptor.Chain, network: Call.Factory): Response {
        val request = chain.request()
        val file = if (request.url.encodedPath.endsWith(TYPING)) null else File(directory, name(request.url.toString() + request.header("Authorization")))
        val asked = clock.millis()
        val turn = turn
        try {
            // A connection that died without a word is not worth the time a bank is given.
            if (file == null || !file.exists() || file.lastModified() <= changedAt) return receive(file, asked, turn) { chain.withReadTimeout(20, TimeUnit.SECONDS).proceed(request) }
            val known = file.readText()
            val savedAt = file.lastModified()
            val call = network.newCall(request)
            val answer = FutureTask { receive(file, asked, turn) { call.execute() } }
            THREADS.execute(answer)
            answer.inTime(chain.call(), call)?.let { return it }
            return saved(request, known, savedAt).also { THREADS.execute { await(answer, known) } }
        } catch (e: ApiException) {
            throw e
        } catch (e: IOException) {
            // A call cancelled because its screen went away says nothing about the network.
            if (chain.call().isCanceled() || file == null || !file.exists()) throw e
            return saved(request, file.readText(), file.lastModified())
        }
    }

    private fun saved(request: Request, text: String, savedAt: Long): Response {
        val since = Instant.ofEpochMilli(savedAt)
        state.value = minOf(since, state.value ?: since)
        return Response.Builder().request(request).protocol(Protocol.HTTP_1_1).code(200).message("Saved")
            .header("Content-Type", JSON).body(text.toResponseBody(JSON.toMediaType())).build()
    }

    /** What the server answers, kept in [file]. */
    private fun receive(file: File?, asked: Long, turn: Int, ask: () -> Response): Response {
        val response = try {
            ask()
        } catch (e: ApiException) {
            reached()
            throw e
        }
        reached()
        if (file == null || response.header("Content-Type")?.startsWith(JSON) != true) return response
        val text = response.body.string()
        write(file, text, asked, turn)
        return response.newBuilder().body(text.toResponseBody(JSON.toMediaType())).build()
    }

    private fun reached() {
        state.value = null
        lostAt = null
    }

    /** The answer, or null when it takes too long. Given up with [asking], the call that wants it. */
    private fun Future<Response>.inTime(asking: Call, call: Call): Response? {
        val start = System.nanoTime()
        val short = lostAt?.let { start - it < HURRIED } == true
        val limit = patience.toNanos() / if (short) 5 else 1
        while (true) {
            try {
                return get(minOf(limit, GLANCE), TimeUnit.NANOSECONDS)
            } catch (e: ExecutionException) {
                throw e.cause ?: e
            } catch (_: TimeoutException) {
                if (asking.isCanceled()) {
                    call.cancel()
                    throw IOException("Canceled")
                }
                if (System.nanoTime() - start < limit) continue
                if (!short) lostAt = System.nanoTime()
                return null
            }
        }
    }

    /** Waits for the [answer] that did not come in time, [known] being shown instead. */
    private fun await(answer: Future<Response>, known: String) {
        val differs = try {
            answer.get().use { it.body.string() } != known
        } catch (e: ExecutionException) {
            val refused = e.cause as? ApiException ?: return
            // Asked again, it ends the session as usual.
            refused.isSignedOut
        }
        // Said offline meanwhile, if the answer came just after.
        state.value = null
        if (differs) lateAnswers.tryEmit(Unit)
    }

    /** Dated when it was [asked]: an answer that took longer than a newer one does not replace it. */
    @Synchronized
    private fun write(file: File, text: String, asked: Long, turn: Int) {
        if (turn != this.turn || file.lastModified() > asked) return
        try {
            directory.mkdirs()
            val temporary = File.createTempFile("answer", null, directory)
            temporary.writeText(text)
            temporary.setLastModified(asked)
            if (!temporary.renameTo(file)) temporary.delete()
        } catch (_: IOException) {
            // A full disk only costs the offline copy.
        }
    }

    /** Drops the answers of screens not opened for two months: each day and each search leaves its own. */
    fun prune() {
        val limit = clock.millis() - Duration.ofDays(60).toMillis()
        directory.listFiles()?.filter { it.lastModified() < limit }?.forEach(File::delete)
    }

    /** Forgets everything, when the User signs out. */
    @Synchronized
    fun clear() {
        turn++
        directory.deleteRecursively()
        state.value = null
    }

    private fun name(key: String) = MessageDigest.getInstance("SHA-256").digest(key.toByteArray()).joinToString("") { "%02x".format(it) }

    private companion object {
        /** Asked at each pause while typing: useless later. */
        const val TYPING = "/categorisation/suggest"
        const val JSON = "application/json"
        val HURRIED: Long = TimeUnit.SECONDS.toNanos(30)
        /** How long before it is seen that nobody waits any more. */
        val GLANCE: Long = TimeUnit.MILLISECONDS.toNanos(100)
        val THREADS: ExecutorService = Executors.newCachedThreadPool { Thread(it, "answers").apply { isDaemon = true } }
    }
}
