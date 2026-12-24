package com.brebond.budgestify.ui.transactions

import android.content.Context
import androidx.compose.foundation.layout.Column
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.text.style.TextAlign
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.brebond.budgestify.R
import com.brebond.budgestify.api.apis.LedgerApi.SignListTransactions
import com.brebond.budgestify.api.models.CategorisationRunGroup
import com.brebond.budgestify.api.models.CategorisationRunInput
import com.brebond.budgestify.api.models.CategorisationRunResult
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.ui.Act
import com.brebond.budgestify.ui.LocalOwner
import com.brebond.budgestify.ui.components.title
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.text
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

/**
 * Changes many lines at once, then says how many, what was left alone, and offers to take all of it back, the rule it made
 * included. [done] says how many lines changed; [undone] runs when they were put back.
 */
fun Act.startRun(done: Context.(Int) -> String = { text(R.string.review_done, "count" to it) }, then: () -> Unit = {}, undone: () -> Unit = {}, input: suspend (Api) -> CategorisationRunInput) {
    var result: CategorisationRunResult? = null
    var shares = false
    var ruleId: String? = null
    invoke(then = {
        then()
        val run = result!!
        val undo: (suspend (Api) -> Unit)? = run.runId?.let { id ->
            { api ->
                undoRun(api, id)
                // Undoing the run gives the lines back but leaves the rule it made.
                ruleId?.let { api.rules.deleteCategorisationRule(it) }
                undone()
            }
        }
        say(undo) { outcome(run, shares, done) }
    }) { api ->
        val run = input(api)
        shares = run.mode == CategorisationRunInput.Mode.SHARE
        val rules = suspend { api.rules.listCategorisationRules(run.householdId).map { it.id }.toSet() }
        val before = if (run.groups.orEmpty().any { it.createRule == true }) rules() else emptySet()
        val made = api.rules.createCategorisationRun(run)
        result = made
        if ((made.rulesCreated ?: 0) > 0) ruleId = try {
            (rules() - before).singleOrNull()
        } catch (_: IOException) {
            null // the lines are filed all the same
        }
    }
}

private fun Context.outcome(run: CategorisationRunResult, shares: Boolean, done: Context.(Int) -> String): String {
    val said = listOfNotNull(
        if (run.categorised > 0) done(run.categorised) else text(R.string.m_runs_unchanged),
        if (run.skipped == 0) null else if (shares) text(R.string.sharing_skipped, "skipped" to run.skipped) else text(R.string.m_runs_skipped, "count" to run.skipped),
        run.rulesCreated?.takeIf { it > 0 }?.let { text(R.string.review_ruleCreated, "count" to it) },
        if ((run.rulesFailed ?: 0) > 0) text(R.string.review_ruleFailed) else null,
        if (run.truncated == true) text(R.string.review_truncated) else null,
    )
    return said.singleOrNull() ?: said.joinToString(" ") { if (it.endsWith('.')) it else "$it." }
}

/** Takes a run back, and says how many lines are as before: those changed since stay as they are. */
suspend fun Act.undoRun(api: Api, runId: String) {
    val back = api.rules.undoCategorisationRun(runId)
    if (back.keptChanged > 0) say(R.string.review_undone_kept, "reverted" to back.reverted, "kept" to back.keptChanged)
    else say(R.string.review_undone, "reverted" to back.reverted)
}

/** The lines without a category of the Merchant of [line], which [owner] just filed. */
class Similar(val owner: String, val line: Transaction, val count: Int, val more: Boolean)

/** Once [line] is filed: are there others of the same Merchant without a category? A help, never a need: no failure is said. */
fun Act.offerSimilar(line: Transaction, before: String?) {
    val merchant = line.merchantKey
    if (line.categoryId == null || line.categoryId == before || merchant == null) return
    graph.scope.launch {
        val owner = graph.signedIn?.owner ?: return@launch
        val page = try {
            graph.api.ledger.listTransactions(
                householdId = line.householdId, merchantKey = merchant, sign = if (line.amount.isNegative) SignListTransactions.OUT else SignListTransactions.IN,
                uncategorised = true, limit = 200,
            )
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            return@launch
        }
        // Without a Household the server lists every line, those of the others too.
        val count = page.transactions.count { it.id != line.id && it.householdId == line.householdId }
        if (count > 0) graph.similar.value = Similar(owner, line, count, page.nextCursor != null)
    }
}

/** Asked over any screen: the one the line was filed from may be closed already. */
@Composable
fun SimilarQuestion() {
    val graph = graph()
    val act = rememberAct()
    val asked by graph.similar.collectAsStateWithLifecycle()
    val similar = asked?.takeIf { it.owner == LocalOwner.current } ?: return
    val line = similar.line
    val apply = { always: Boolean ->
        act.startRun {
            val sign = if (line.amount.isNegative) CategorisationRunGroup.Sign.OUT else CategorisationRunGroup.Sign.IN
            CategorisationRunInput(CategorisationRunInput.Mode.GROUPS, householdId = line.householdId, groups = listOf(CategorisationRunGroup(line.merchantKey!!, sign, line.categoryId!!, createRule = always)))
        }
    }
    Ask(
        text(if (similar.more) R.string.tx_similar_questionMore else R.string.tx_similar_question, "count" to similar.count),
        text(R.string.m_tx_similarMerchant, "merchant" to (line.merchant ?: line.title())),
        text(R.string.tx_similar_no), { graph.similar.value = null },
        text(R.string.tx_similar_apply) to { apply(false) },
        text(R.string.m_tx_similarAlways) to { apply(true) },
    )
}

/** A question with more than one way to say yes; [no] gives up. */
@Composable
fun Ask(title: String, body: String?, no: String, onClose: () -> Unit, vararg choices: Pair<String, () -> Unit>) = AlertDialog(
    onClose, title = { Text(title) }, text = body?.let { { Text(it) } },
    confirmButton = {
        Column(horizontalAlignment = Alignment.End) {
            for ((label, choose) in choices) TextButton({ onClose(); choose() }) { Text(label, textAlign = TextAlign.End) }
            TextButton(onClose) { Text(no) }
        }
    },
)
