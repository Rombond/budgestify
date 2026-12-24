package com.brebond.budgestify.app

import android.app.Activity
import android.content.Context
import android.hardware.biometrics.BiometricManager
import android.hardware.biometrics.BiometricManager.Authenticators.BIOMETRIC_WEAK
import android.hardware.biometrics.BiometricManager.Authenticators.DEVICE_CREDENTIAL
import android.hardware.biometrics.BiometricPrompt
import android.os.CancellationSignal
import android.os.SystemClock
import com.brebond.budgestify.R
import com.brebond.budgestify.ui.text
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/** Hides the app behind the device's fingerprint, face or code, when the User asked for it. */
class AppLock(private val settings: AppSettings) {
    private val state = MutableStateFlow(settings.values.value.lock)
    val locked: StateFlow<Boolean> = state.asStateFlow()
    private var leftAt: Long? = null

    /** The app is no longer on screen. */
    fun left() { leftAt = SystemClock.elapsedRealtime() }

    /** Back on screen: locked again after a minute away, not after a glance at another app. */
    fun returned() {
        val away = leftAt?.let { SystemClock.elapsedRealtime() - it } ?: return
        leftAt = null
        if (settings.values.value.lock && away > GRACE_MS) state.value = true
    }

    fun available(context: Context) =
        context.getSystemService(BiometricManager::class.java).canAuthenticate(ALLOWED) == BiometricManager.BIOMETRIC_SUCCESS

    /** Asks the system to recognise the User. [done] is only called when it did. */
    fun ask(activity: Activity, done: () -> Unit) {
        BiometricPrompt.Builder(activity)
            .setTitle(activity.text(R.string.m_lock_title))
            .setAllowedAuthenticators(ALLOWED)
            .build()
            .authenticate(CancellationSignal(), activity.mainExecutor, object : BiometricPrompt.AuthenticationCallback() {
                override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) = done()
            })
    }

    fun unlock(activity: Activity) = ask(activity) { state.value = false }

    private companion object {
        const val ALLOWED = BIOMETRIC_WEAK or DEVICE_CREDENTIAL
        const val GRACE_MS = 60_000L
    }
}
