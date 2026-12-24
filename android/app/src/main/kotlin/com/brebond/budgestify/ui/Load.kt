package com.brebond.budgestify.ui

import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.lifecycle.viewmodel.compose.viewModel
import com.brebond.budgestify.app.AppGraph
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.session.Api
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.stateIn

/** What a screen reads: the last [value] stays while it is [loading] again or after an [error]. */
data class Load<out T>(val value: T? = null, val error: Throwable? = null, val loading: Boolean = true)

/**
 * Reads something from the server while a screen shows it: when it appears, when the User asks, and when anything
 * was changed in the app ([AppGraph.changes]).
 */
@OptIn(ExperimentalCoroutinesApi::class)
class Loader<T>(changes: Flow<Int>, private val read: suspend () -> T) : ViewModel() {
    private val asked = MutableStateFlow(0)
    private var last: T? = null

    val state: StateFlow<Load<T>> = combine(changes, asked) { a, b -> a to b }.flatMapLatest {
        flow {
            emit(Load(last))
            try {
                last = read()
                emit(Load(last, loading = false))
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                emit(Load(last, e, loading = false))
            }
        }
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), Load())

    fun refresh() { asked.value++ }
}

class Loading<T>(val state: Load<T>, val refresh: () -> Unit)

/** For one subject read with other arguments (a filter, a period): what was shown stays until the new answer. */
@Composable
fun <T> Loading<T>.keeping(): Loading<T> {
    var last by remember { mutableStateOf<T?>(null) }
    SideEffect { if (state.value != null) last = state.value }
    return if (state.value != null || last == null) this else Loading(state.copy(value = last), refresh)
}

/** Who is signed in: what one User read is never shown to the next one on this device. */
val LocalOwner = staticCompositionLocalOf { "" }

/** Reads with the session's client; [key] names what is read, with its arguments. */
@Composable
fun <T> load(key: String, read: suspend (Api) -> T): Loading<T> {
    val graph = graph()
    val loader = viewModel(key = "${LocalOwner.current} $key") { Loader(graph.changes) { read(graph.api) } }
    val state by loader.state.collectAsStateWithLifecycle()
    return Loading(state, loader::refresh)
}
