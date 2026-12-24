package com.brebond.budgestify.session

import kotlinx.serialization.KSerializer
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.JsonElement
import com.brebond.budgestify.api.apis.AuthApi
import com.brebond.budgestify.api.apis.BudgetApi
import com.brebond.budgestify.api.apis.ConnectionsApi
import com.brebond.budgestify.api.apis.LedgerApi
import com.brebond.budgestify.api.apis.NotificationsApi
import com.brebond.budgestify.api.apis.PortfolioApi
import com.brebond.budgestify.api.apis.RecurringApi
import com.brebond.budgestify.api.apis.ReportsApi
import com.brebond.budgestify.api.apis.RulesApi
import com.brebond.budgestify.api.apis.SharingApi
import com.brebond.budgestify.api.apis.SystemApi
import com.brebond.budgestify.api.infrastructure.Serializer
import com.brebond.budgestify.api.models.Error
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import okhttp3.Response
import java.time.Duration
import kotlinx.serialization.SerializationException

/**
 * The generated client of one server, with what every call needs: the token of this device, refusals as [ApiException],
 * the last known answers when the server does not answer ([SavedAnswers]).
 */
class Api(
    val serverUrl: String,
    http: OkHttpClient,
    token: () -> String?,
    saved: SavedAnswers? = null,
    onSignedOut: (token: String) -> Unit = {},
) {
    private val base = "$serverUrl/api/v1"
    private val direct = http.newBuilder().followRedirects(false).build()
    private val client = direct.newBuilder()
        .addInterceptor(Authorize(token, onSignedOut))
        .apply { if (saved != null) addInterceptor(saved.over(direct.newBuilder().readTimeout(Duration.ofSeconds(20)).addInterceptor(Refusals).build())) }
        .addInterceptor(Refusals)
        .build()

    val auth = AuthApi(base, client)
    val budget = BudgetApi(base, client)
    val connections = ConnectionsApi(base, client)
    val ledger = LedgerApi(base, client)
    val notifications = NotificationsApi(base, client)
    val portfolio = PortfolioApi(base, client)
    val recurring = RecurringApi(base, client)
    val reports = ReportsApi(base, client)
    val rules = RulesApi(base, client)
    val sharing = SharingApi(base, client)
    val system = SystemApi(base, client)

    private class Authorize(val token: () -> String?, val onSignedOut: (String) -> Unit) : Interceptor {
        override fun intercept(chain: Interceptor.Chain): Response {
            val token = token() ?: return chain.proceed(chain.request())
            try {
                return chain.proceed(chain.request().newBuilder().header("Authorization", "Bearer $token").build())
            } catch (e: ApiException) {
                if (e.isSignedOut) onSignedOut(token)
                throw e
            }
        }
    }

    /** Turns every answer that is not one of the API's successes into an exception, before the generated code sees it. */
    private object Refusals : Interceptor {
        override fun intercept(chain: Interceptor.Chain): Response {
            val response = chain.proceed(chain.request())
            if (response.isSuccessful) {
                // The login page of a proxy or of a Wi-Fi network, not the API.
                if (response.header("Content-Type")?.startsWith("text/html") != true) return response
                response.close()
                throw UnreachableException("a web page, not a Budgestify answer", response.code)
            }
            response.use {
                val error = try {
                    json.decodeFromString<Error>(it.body.string())
                } catch (_: SerializationException) {
                    throw UnreachableException("not a Budgestify answer", it.code)
                }
                throw ApiException(it.code, error.code, error.message, it.header("Retry-After")?.toLongOrNull(), error.reason?.value)
            }
        }
    }

    private object AnyAsJson : KSerializer<Any> {
        private val json = JsonElement.serializer()
        override val descriptor = json.descriptor
        override fun deserialize(decoder: Decoder): Any = decoder.decodeSerializableValue(json)
        override fun serialize(encoder: Encoder, value: Any) = encoder.encodeSerializableValue(json, value as JsonElement)
    }

    companion object {
        init {
            // An absent field is left out: the server refuses a null.
            Serializer.kotlinxSerializationJsonConfiguration = { explicitNulls = false }
            // The snapshots of a history have no fixed shape: they are read as JSON.
            Serializer.kotlinxSerializationAdaptersConfiguration = { contextual(Any::class, AnyAsJson) }
        }

        /** The generated client's JSON, for what the app stores in the API's own shapes. */
        val json get() = Serializer.kotlinxSerializationJson
    }
}
