package com.brebond.budgestify.session

import java.security.MessageDigest
import java.security.SecureRandom
import java.util.Base64

/** The proof that the app finishing an OIDC login is the one that started it (RFC 7636). */
internal object Pkce {
    private val encoder = Base64.getUrlEncoder().withoutPadding()

    fun verifier(): String = encoder.encodeToString(ByteArray(32).also { SecureRandom().nextBytes(it) })
    fun challenge(verifier: String): String = encoder.encodeToString(MessageDigest.getInstance("SHA-256").digest(verifier.toByteArray(Charsets.US_ASCII)))
}
