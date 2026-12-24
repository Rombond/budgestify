package com.brebond.budgestify.app

import android.content.Context
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

enum class ThemeChoice { LIGHT, DARK, SYSTEM }

/** The choices of this device: nothing here is secret nor known by the server. */
class AppSettings(context: Context) {
    data class Values(
        val theme: ThemeChoice = ThemeChoice.SYSTEM,
        val dynamicColor: Boolean = false,
        val hideAmounts: Boolean = false,
        val lock: Boolean = false,
        /** Seconds away from the app before it locks again. */
        val lockAfter: Int = 60,
        /** The Household the "Foyer" tab opens on. */
        val householdId: String? = null,
        /** The Account of the last entry typed here: the next one most likely goes there too. */
        val accountId: String? = null,
        /** Where the User's days begin, read with the [com.brebond.budgestify.ui.Book]: a widget needs it before that. */
        val zone: String? = null,
    )

    private val prefs = context.getSharedPreferences("settings", Context.MODE_PRIVATE)
    private val current = MutableStateFlow(
        Values(
            theme = ThemeChoice.entries.firstOrNull { it.name == prefs.getString("theme", null) } ?: ThemeChoice.SYSTEM,
            dynamicColor = prefs.getBoolean("dynamicColor", false),
            hideAmounts = prefs.getBoolean("hideAmounts", false),
            lock = prefs.getBoolean("lock", false),
            lockAfter = prefs.getInt("lockAfter", 60),
            householdId = prefs.getString("householdId", null),
            accountId = prefs.getString("accountId", null),
            zone = prefs.getString("zone", null),
        ),
    )
    val values: StateFlow<Values> = current.asStateFlow()

    fun update(change: (Values) -> Values) {
        val next = change(current.value)
        prefs.edit().putString("theme", next.theme.name).putBoolean("dynamicColor", next.dynamicColor)
            .putBoolean("hideAmounts", next.hideAmounts).putBoolean("lock", next.lock).putInt("lockAfter", next.lockAfter).putString("householdId", next.householdId).putString("accountId", next.accountId).putString("zone", next.zone).apply()
        current.value = next
    }
}
