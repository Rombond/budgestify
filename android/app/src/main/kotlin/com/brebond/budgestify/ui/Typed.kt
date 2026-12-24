package com.brebond.budgestify.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.autoSaver
import androidx.compose.runtime.saveable.rememberSaveable
import kotlin.reflect.KProperty

/**
 * What is typed in a form, found again by its [name]. Without one it is found by its place on screen, and lost when the
 * form goes from a window to the whole screen: a tablet that is turned, a foldable that is closed.
 */
@Suppress("DEPRECATION") // of the key: names are unique in a form, and each form keeps its own
@Composable
fun <T> rememberTyped(name: String, saver: Saver<T, out Any> = autoSaver(), init: () -> MutableState<T>): MutableState<T> =
    rememberSaveable(stateSaver = saver, key = name, init = init)

/** Whether [values], all that a form lets one choose or type, are no longer those it opened with. */
@Composable
fun rememberChanged(vararg values: Any?): Boolean {
    val now = values.joinToString("\u0000")
    val first by rememberTyped("first") { mutableStateOf(now) }
    return now != first
}

/** What is looked at, [now] until something else is picked: an app left open for days follows the calendar. */
class Followed(private val picked: MutableState<String?>, private val now: String) {
    operator fun getValue(owner: Any?, property: KProperty<*>): String = picked.value ?: now
    operator fun setValue(owner: Any?, property: KProperty<*>, value: String) {
        picked.value = value.takeIf { it != now }
    }
}

@Composable
fun rememberFollowed(now: String): Followed = Followed(rememberSaveable { mutableStateOf(null) }, now)
