package com.brebond.budgestify.ui

import android.content.Context
import androidx.annotation.StringRes
import androidx.compose.material3.SnackbarDuration
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.SnackbarResult
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewmodel.compose.viewModel
import com.brebond.budgestify.R
import com.brebond.budgestify.app.AppGraph
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.session.ApiException
import com.brebond.budgestify.ui.nav.LocalSnackbar
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import java.io.IOException
import java.util.UUID
import kotlinx.coroutines.CancellationException

/**
 * Changes something on the server, one change at a time: says when it is done or why it was refused, and has every screen
 * read again. It goes on when the screen that asked is closed, and is still the same one after the phone was turned.
 */
@Stable
class Act(internal val graph: AppGraph) : ViewModel() {
    var busy by mutableStateOf(false)
        private set

    /** How the last attempt of a dialog ended: the one on screen by then, the phone may have been turned, reacts to it. */
    class Outcome(val attempt: String, @StringRes val problem: Int?)
    var outcome by mutableStateOf<Outcome?>(null)

    /** Those of the activity shown now: turning the phone makes another one. */
    internal lateinit var snackbar: SnackbarHostState
    internal lateinit var context: Context

    /**
     * [then] runs once done, when something else can already be asked for; [undo] offers to take it back. What went wrong is
     * said in a message, or given to [onProblem]; [conflict] is what the server's "conflict" means for this change.
     */
    operator fun invoke(@StringRes done: Int? = null, undo: (suspend (Api) -> Unit)? = null, then: () -> Unit = {}, onProblem: ((Int) -> Unit)? = null, @StringRes conflict: Int? = null, change: suspend (Api) -> Unit) {
        var failure: Exception? = null
        run({
            try {
                change(graph.api)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                // Not only the network: an answer of a newer server that cannot be read must not stop the app.
                failure = e
            }
        }) {
            // Refused: what is on screen is probably no longer true, it is read again too.
            if (failure !is IOException || failure is ApiException) graph.changed()
            if (failure == null) then()
            val problem = if ((failure as? ApiException)?.code == "conflict" && conflict != null) conflict else failure?.explanation()
            if (problem != null && onProblem != null) return@run onProblem(problem)
            val message = problem ?: done
            val wait = (failure as? ApiException)?.retryAfterSeconds
            if (problem == R.string.error_rate_limited_later && wait != null) return@run say(R.string.error_rate_limited, "seconds" to wait)
            if (message != null) say(message, undo = undo.takeIf { failure == null })
        }
    }

    /** Runs [work], then [after], unless something else is still running. */
    fun run(work: suspend () -> Unit, after: () -> Unit = {}) {
        if (busy) return
        busy = true
        graph.scope.launch(Dispatchers.Main) {
            try {
                work()
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // A full disk, for one: what was typed stays on screen.
                return@launch say(R.string.error_generic)
            } finally {
                busy = false
            }
            after()
        }
    }

    /** Shows a message, without waiting for it to go. */
    fun say(@StringRes message: Int, vararg args: Pair<String, Any>, undo: (suspend (Api) -> Unit)? = null) = say(undo) { text(message, *args) }

    /** The same for [words] made of several texts. */
    fun say(undo: (suspend (Api) -> Unit)? = null, words: Context.() -> String) {
        graph.scope.launch(Dispatchers.Main) {
            snackbar.currentSnackbarData?.dismiss()
            val message = context.words()
            val duration = if (undo != null) SnackbarDuration.Indefinite else if (message.length > 80) SnackbarDuration.Long else SnackbarDuration.Short
            val answer = snackbar.showSnackbar(message, if (undo != null) context.text(R.string.review_undo) else null, duration = duration)
            if (answer == SnackbarResult.ActionPerformed && undo != null) invoke(change = undo)
        }
    }
}

@Composable
fun rememberAct(): Act {
    val graph = graph()
    val snackbar = LocalSnackbar.current
    val context = LocalContext.current
    return viewModel(key = "act") { Act(graph) }.also {
        it.snackbar = snackbar
        it.context = context
    }
}

/**
 * For a sheet that stays open until its change is recorded: what to give as its `then`. [onDone] is that of the sheet on
 * screen by then, the phone may have been turned.
 */
@Composable
fun rememberDone(act: Act, onDone: () -> Unit): () -> Unit {
    val attempt = rememberSaveable { UUID.randomUUID().toString() }
    val outcome = act.outcome
    LaunchedEffect(outcome) {
        if (outcome?.attempt != attempt) return@LaunchedEffect
        act.outcome = null
        onDone()
    }
    return { act.outcome = Act.Outcome(attempt, null) }
}
