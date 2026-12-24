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

    /** The app is no longer on screen; not called when it is only drawn again, turned or folded. */
    fun left() { leftAt = SystemClock.elapsedRealtime() }

    /** Back on screen: locked again after the time the User chose. Signed out there is nothing to hide, and the password will have been typed. */
    fun returned(signedIn: Boolean) {
        val away = leftAt?.let { SystemClock.elapsedRealtime() - it } ?: return
        leftAt = null
        if (signedIn && settings.values.value.lock && away >= settings.values.value.lockAfter * 1000L) state.value = true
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

    fun open() { state.value = false }

    /** Once signed out there is nothing left to hide. */
    fun off() {
        settings.update { it.copy(lock = false) }
        open()
    }

    fun unlock(activity: Activity) = ask(activity, ::open)

    private companion object {
        const val ALLOWED = BIOMETRIC_WEAK or DEVICE_CREDENTIAL
    }
}
