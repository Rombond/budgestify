package com.brebond.budgestify.push

import com.brebond.budgestify.BudgestifyApp
import com.google.firebase.messaging.FirebaseMessaging
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlin.coroutines.resume

/** Firebase Cloud Messaging, only in builds that have a `google-services.json`. */
fun pushSource(): PushSource? = object : PushSource {
    override suspend fun token(): String? = suspendCancellableCoroutine { wait ->
        FirebaseMessaging.getInstance().token.addOnCompleteListener { if (wait.isActive) wait.resume(if (it.isSuccessful) it.result else null) }
    }

    override fun forget() { FirebaseMessaging.getInstance().deleteToken() }
}

/** While the app is closed the system shows the notification itself; open, the app does. */
class MessagingService : FirebaseMessagingService() {
    private val push get() = (application as BudgestifyApp).graph.push

    override fun onNewToken(token: String) = push.renewed()

    override fun onMessageReceived(message: RemoteMessage) {
        val shown = message.notification ?: return
        push.show(message.data["event"].orEmpty(), message.data["id"].orEmpty(), shown.title.orEmpty(), shown.body.orEmpty())
    }
}
