package com.brebond.budgestify.ui

import android.content.Context
import androidx.annotation.StringRes
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.SnackbarResult
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import com.brebond.budgestify.R
import com.brebond.budgestify.app.AppGraph
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.session.ApiException
import com.brebond.budgestify.ui.nav.LocalSnackbar
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import java.io.IOException
import kotlinx.coroutines.CancellationException

/**
 * Changes something on the server, one change at a time: says when it is done or why it was refused, and has every screen
 * read again. It goes on when the screen that asked is closed.
 */
@Stable
class Act(private val graph: AppGraph, private val snackbar: SnackbarHostState, private val context: Context) {
    var busy by mutableStateOf(false)
        private set

    /** [then] runs once done; [undo] offers to take it back. */
    operator fun invoke(@StringRes done: Int? = null, undo: (suspend (Api) -> Unit)? = null, then: () -> Unit = {}, change: suspend (Api) -> Unit) {
        if (busy) return
        busy = true
        graph.scope.launch(Dispatchers.Main) {
            val failure = try {
                change(graph.api)
                null
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                // Not only the network: an answer of a newer server that cannot be read must not stop the app.
                e
            } finally {
                busy = false
            }
            // Refused: what is on screen is probably no longer true, it is read again too.
            if (failure == null || failure !is IOException || failure is ApiException) graph.changed()
            if (failure == null) then()
            val message = failure?.explanation() ?: done ?: return@launch
            snackbar.currentSnackbarData?.dismiss()
            val answer = snackbar.showSnackbar(context.text(message), if (failure == null && undo != null) context.text(R.string.review_undo) else null)
            if (answer == SnackbarResult.ActionPerformed && undo != null) invoke(change = undo)
        }
    }
}

@Composable
fun rememberAct(): Act {
    val graph = graph()
    val snackbar = LocalSnackbar.current
    val context = LocalContext.current
    return remember(graph, snackbar, context) { Act(graph, snackbar, context) }
}
