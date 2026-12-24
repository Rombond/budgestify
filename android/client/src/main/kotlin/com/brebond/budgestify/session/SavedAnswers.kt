package com.brebond.budgestify.session

import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import okhttp3.Interceptor
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import java.io.File
import java.io.IOException
import java.security.MessageDigest
import java.time.Clock
import java.time.Instant

/**
 * Keeps the last answer of every read in [directory] and gives it back when the server cannot be reached, so the app
 * still shows the last known data. [offlineSince] is the time of the oldest one shown, null while the server answers.
 */
class SavedAnswers(private val directory: File, private val clock: Clock = Clock.systemUTC()) : Interceptor {
    private val state = MutableStateFlow<Instant?>(null)
    val offlineSince: StateFlow<Instant?> = state.asStateFlow()

    override fun intercept(chain: Interceptor.Chain): Response {
        val request = chain.request()
        val file = if (request.method == "GET") File(directory, name(request.url.toString() + request.header("Authorization"))) else null
        val response = try {
            chain.proceed(request)
        } catch (e: ApiException) {
            state.value = null
            throw e
        } catch (e: IOException) {
            // A call cancelled because its screen went away says nothing about the network.
            if (chain.call().isCanceled() || file == null || !file.exists()) throw e
            val savedAt = Instant.ofEpochMilli(file.lastModified())
            state.value = minOf(savedAt, state.value ?: savedAt)
            return Response.Builder().request(request).protocol(Protocol.HTTP_1_1).code(200).message("Saved")
                .header("Content-Type", JSON).body(file.readText().toResponseBody(JSON.toMediaType())).build()
        }
        state.value = null
        if (file == null || response.header("Content-Type")?.startsWith(JSON) != true) return response
        val text = response.body.string()
        write(file, text)
        return response.newBuilder().body(text.toResponseBody(JSON.toMediaType())).build()
    }

    private fun write(file: File, text: String) {
        try {
            directory.mkdirs()
            val temporary = File.createTempFile("answer", null, directory)
            temporary.writeText(text)
            temporary.setLastModified(clock.millis())
            if (!temporary.renameTo(file)) temporary.delete()
        } catch (_: IOException) {
            // A full disk only costs the offline copy.
        }
    }

    /** Forgets everything, when the User signs out. */
    fun clear() {
        directory.deleteRecursively()
        state.value = null
    }

    private fun name(key: String) = MessageDigest.getInstance("SHA-256").digest(key.toByteArray()).joinToString("") { "%02x".format(it) }

    private companion object {
        const val JSON = "application/json"
    }
}
