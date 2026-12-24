package com.brebond.budgestify.session

import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/** An invitation as it was given: a [link], which says its server too, or its [code] alone. */
class Invitation(val code: String, val link: HttpUrl?) {
    companion object {
        /**
         * "https://budget.example.org/register#invite=…": after the "#", the code is never sent to a server or written in its
         * logs. Older links have it after a "?".
         */
        fun of(typed: String): Invitation? {
            val text = typed.trim().ifEmpty { return null }
            if ("://" !in text && text.none { it in "?#" }) return Invitation(text, null)
            val link = (if ("://" in text) text else "https://$text").toHttpUrlOrNull() ?: return null
            // Read like a query.
            val fragment = link.newBuilder().encodedQuery(link.encodedFragment).build()
            val code = listOf(fragment, link).firstNotNullOfOrNull { it.queryParameter("invite")?.ifEmpty { null } } ?: return null
            return Invitation(code, link)
        }
    }
}
