package com.brebond.budgestify.session

import java.io.IOException

/** The server refused: [code], and [reason] for some, are what the app branches on; the message is for logs and never shown. */
class ApiException(val status: Int, val code: String, message: String, val retryAfterSeconds: Long? = null, val reason: String? = null) : IOException("$status $code: $message") {
    val isSignedOut get() = status == 401 && code == "unauthorized"
}

/** Nobody answered, or not Budgestify: a proxy's error page, a captive portal. */
class UnreachableException(cause: String, val status: Int? = null) : IOException(cause)
