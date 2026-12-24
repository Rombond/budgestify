package com.brebond.budgestify.ui.transactions

import com.brebond.budgestify.ui.dayNow
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.foundation.layout.fillMaxWidth
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Account
import com.brebond.budgestify.api.models.AccountType
import com.brebond.budgestify.api.models.AuditEntry
import com.brebond.budgestify.api.models.CategorySuggestResult
import com.brebond.budgestify.api.models.Household
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.api.models.TransactionInput
import com.brebond.budgestify.api.models.TransferInput
import com.brebond.budgestify.app.AppGraph
import com.brebond.budgestify.app.SendWaiting
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.offline.Outbox
import com.brebond.budgestify.offline.WaitingEntry
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.NO_CATEGORY
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.canManage
import com.brebond.budgestify.ui.components.AccountSheet
import com.brebond.budgestify.ui.components.AccountTile
import com.brebond.budgestify.ui.components.AmountField
import com.brebond.budgestify.ui.components.CategorySheet
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Chosen
import com.brebond.budgestify.ui.components.DateDialog
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.FormPage
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.MenuTile
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SwitchRow
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.dayShort
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.home.NoAccount
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.refusal
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberChanged
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import java.io.IOException
import java.time.LocalDate
import kotlinx.coroutines.withTimeoutOrNull

private enum class Kind { SPENDING, INCOME, TRANSFER }
private enum class Picking { CATEGORY, ACCOUNT, TO_ACCOUNT, DATE, CHARGED }

/** Types a new entry, corrects one that waits to be sent, or changes a recorded Transaction. */
@Composable
fun NewTransactionScreen(route: Route.NewTransaction) {
    val graph = graph()
    if (LocalBook.current.state.value == null) return
    // What is corrected, read once; the form keeps its own values from then on.
    val start by produceState<Start?>(if (route.waiting == null && route.transactionId == null) Start(null, null) else null) {
        if (value != null) return@produceState
        val owner = graph.signedIn?.owner ?: return@produceState
        value = if (route.waiting != null) {
            val entry = graph.outbox.entries(owner).first().firstOrNull { it.key == route.waiting }
            Start(entry, null, R.string.m_waiting_sentMeanwhile.takeIf { entry == null })
        } else try {
            graph.api.ledger.getTransaction(route.transactionId!!).let { Start(null, it, mine = !it.shared || graph.recorded(it)) }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            Start(null, null, e.explanation())
        }
    }
    val found = start ?: return
    // Never an empty form in place of the line that was asked for: saving it would record another one.
    if (found.problem == null) Form(route, found)
    else FormPage(text(R.string.tx_title), text(R.string.common_save), {}, enabled = false, busy = false, dirty = false) { Footnote(text(found.problem)) }
}

/** Whether the User recorded [line] themselves; without an answer the line can still be corrected. */
private suspend fun AppGraph.recorded(line: Transaction): Boolean = try {
    api.ledger.getTransactionHistory(line.id).any { it.entityType == AuditEntry.EntityType.TRANSACTION && it.action == AuditEntry.Action.CREATE && it.actorId == signedIn?.user?.id }
} catch (_: IOException) {
    false
}

/** [mine]: the User recorded the line themselves. */
private class Start(val waiting: WaitingEntry?, val recorded: Transaction?, val problem: Int? = null, val mine: Boolean = true)

@Composable
private fun Form(route: Route.NewTransaction, start: Start) {
    val known = book
    val graph = graph()
    val navigator = LocalNavigator.current
    val context = LocalContext.current
    val act = rememberAct()
    val decimal = decimalSeparator(locale())
    val accounts = book.lineAccounts
    val line = start.recorded
    val typed = start.waiting?.transaction
    val transfer = start.waiting?.transfer

    val last = remember { graph.settings.values.value.accountId }
    val usual = (accounts.firstOrNull { it.id == last } ?: accounts.firstOrNull { it.type == AccountType.CHECKING && it.householdId == null } ?: accounts.firstOrNull())?.id
    // In another currency than the Account's, its figures would be wrong.
    val amountBefore = line?.amount ?: typed?.amount ?: transfer?.amount ?: route.amount?.takeIf { it.currency == book.account(route.accountId ?: usual)?.currency }
    var kind by rememberTyped("kind") { mutableStateOf(if (transfer != null) Kind.TRANSFER else if (amountBefore != null && !amountBefore.isNegative) Kind.INCOME else Kind.SPENDING) }
    var amountText by rememberTyped("amountText") { mutableStateOf(amountBefore?.abs()?.input(decimal).orEmpty()) }
    var accountId by rememberTyped("accountId") { mutableStateOf(line?.accountId ?: typed?.accountId ?: transfer?.fromAccountId ?: route.accountId ?: usual) }
    var toAccountId by rememberTyped("toAccountId") { mutableStateOf(transfer?.toAccountId) }
    var day by rememberTyped("day") { mutableStateOf(line?.date ?: typed?.date ?: transfer?.date ?: route.date ?: dayNow().toString()) }
    var description by rememberTyped("description") { mutableStateOf(line?.description ?: typed?.description ?: transfer?.description ?: route.description.orEmpty()) }
    var note by rememberTyped("note") { mutableStateOf(line?.note ?: typed?.note ?: transfer?.note ?: "") }
    // Only the rate is sent: what was received is found again from it.
    var received by rememberTyped("received") { mutableStateOf(transfer?.rate?.let { rate -> known.account(transfer.toAccountId)?.let { transfer.amount.at(rate, it.currency) } }?.input(decimal).orEmpty()) }
    /** On a joint Account, the Member whose own expense it is. */
    var charged by rememberTyped("charged") { mutableStateOf((line?.personalChargeUserId ?: typed?.personalChargeUserId)?.ifEmpty { null }) }
    var categoryId by rememberTyped("categoryId") { mutableStateOf(line?.categoryId ?: typed?.categoryId ?: route.categoryId) }
    var chosen by rememberTyped("chosen") { mutableStateOf(categoryId != null) }
    var sharedWith by rememberTyped("sharedWith") { mutableStateOf(line?.householdId?.takeIf { line.shared } ?: typed?.householdId?.takeIf { typed.shared == true } ?: route.householdId) }
    var asking by rememberTyped("asking") { mutableStateOf<Picking?>(null) }
    // Found again with the form when the app was stopped while saving: the same entry is not recorded twice.
    var key by rememberTyped("key") { mutableStateOf(start.waiting?.key ?: Outbox.newKey()) }

    val account = book.account(accountId)
    val toAccount = book.account(toAccountId)
    val currency = line?.amount?.currency ?: account?.currency ?: "CAD"
    val amount = Money.parse(amountText, currency, decimal)?.takeIf { it.minor > 0 }
    // Another Member's Account is not visible here: their line keeps its Account and its sharing.
    val theirs = line != null && account == null && accountId == line.accountId
    // A line on a joint Account belongs to its Household; another one to the Household it is shared with. A recorded line
    // stays in its Household when it is no longer shared: its category is one of those.
    val home = { of: Account?, shared: String? -> of?.householdId ?: shared ?: line?.householdId }
    val householdId = home(account, sharedWith)
    val joint = account?.householdId
    // Set by whoever recorded the line; only an admin of the Household takes it away or gives it to someone else.
    val keepsCharge = line != null && joint != null && !known.canManage(joint) && (line.personalChargeUserId != null || !start.mine)
    val exchanged = kind == Kind.TRANSFER && account != null && toAccount != null && toAccount.currency != account.currency
    val rate = if (exchanged) Money.parse(received, toAccount!!.currency, decimal)?.let { amount?.rateTo(it) } else null
    val signed = if (kind == Kind.SPENDING) amount?.let { -it } else amount

    var suggestions by remember { mutableStateOf<CategorySuggestResult?>(null) }
    LaunchedEffect(description, accountId, householdId, signed) {
        if (line != null || kind == Kind.TRANSFER || accountId == null || description.trim().length < 3) { suggestions = null; return@LaunchedEffect }
        delay(400)
        suggestions = try {
            graph.api.rules.suggestCategory(description.trim(), accountId!!, signed?.minor?.toString(), householdId)
        } catch (_: IOException) {
            null // a help, never a need
        }
        if (!chosen) categoryId = suggestions?.suggestion?.categoryId
    }

    val dirty = rememberChanged(kind, amountText, accountId, toAccountId, day, description, categoryId.takeIf { chosen }, sharedWith, note, received, charged)
    val ready = amount != null && (account != null || theirs) && (kind != Kind.TRANSFER || (toAccount != null && toAccount.id != accountId && (!exchanged || rate != null)))
    val save = save@{
        if (!ready) return@save
        if (line != null) {
            act(R.string.tx_saved, then = navigator.closing()) { api ->
                val input = line.input().copy(
                    accountId = accountId!!, amount = signed!!, date = day, description = description.trim(), categoryId = categoryId, note = note.trim(),
                    shared = if (theirs) line.shared else sharedWith != null || account!!.householdId != null, householdId = householdId,
                    // Empty, it takes the mark away.
                    personalChargeUserId = if (joint == null) line.personalChargeUserId else charged ?: if (line.personalChargeUserId == null) null else "",
                )
                act.offerSimilar(api.ledger.updateTransaction(line.id, input), line.categoryId)
            }
            return@save
        }
        val owner = graph.signedIn?.owner ?: return@save
        val asTransfer = if (kind == Kind.TRANSFER) TransferInput(accountId!!, toAccountId!!, amount!!, day, rate = rate, description = description.trim().ifEmpty { null }, note = note.trim().ifEmpty { null }) else null
        val asLine = if (kind != Kind.TRANSFER) TransactionInput(accountId!!, signed!!, day, description.trim(), householdId, shared = sharedWith != null || account!!.householdId != null, personalChargeUserId = charged.takeIf { joint != null }, categoryId = categoryId, note = note.trim().ifEmpty { null }) else null
        val close = navigator.closing()
        act.run({
            val waiting = start.waiting
            // An entry the server may already have cannot change: what was typed here is not what was sent.
            if ((waiting != null || graph.outbox.entries(owner).first().any { it.key == key }) && !graph.outbox.edit(key, asLine, asTransfer)) {
                return@run act.say(R.string.m_waiting_sentMeanwhile)
            }
            if (waiting == null) asLine?.let { graph.outbox.add(owner, it, key) } ?: graph.outbox.add(owner, asTransfer!!, key)
            // Before sending: the app may be stopped while it waits for the answer.
            SendWaiting.schedule(context)
            // Past this it is kept like one typed offline: sent again with its key, it is still recorded once.
            val sent = withTimeoutOrNull(8_000) { graph.send(owner) } ?: Outbox.Sent.LATER
            val refused = graph.outbox.entries(owner).first().firstOrNull { it.key == key }?.refusal
            graph.settings.update { it.copy(accountId = accountId) }
            if (refused != null && waiting == null) {
                graph.outbox.delete(key) // still in the form, to correct
                return@run act.say(refusal(refused))
            }
            graph.changed()
            key = Outbox.newKey()
            close()
            act.say(if (refused != null) refusal(refused) else if (sent == Outbox.Sent.ALL) R.string.tx_created else R.string.m_waiting_saved)
        })
    }

    FormPage(text(if (line == null) R.string.tx_new else R.string.tx_title), text(R.string.common_save), save, ready, act.busy, dirty) {
        if (accounts.isEmpty() && line == null && start.waiting == null) return@FormPage NoAccount(navigator::back)
        start.waiting?.refusal?.let { Text(text(R.string.m_waiting_refused, "reason" to text(refusal(it))), color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium) }
        val kinds = listOf(Kind.SPENDING to text(R.string.tx_kind_spending), Kind.INCOME to text(R.string.tx_kind_income))
        Choice(if (line == null) kinds + (Kind.TRANSFER to text(R.string.tx_transfer)) else kinds, kind) { kind = it }
        AmountField(amountText, { amountText = it }, currency, text(R.string.tx_field_amount), focused = line == null && start.waiting == null)
        if (kind == Kind.TRANSFER) GroupCard {
            PickRow(text(R.string.m_transfer_from), account?.name ?: text(R.string.settlements_field_pick), { account?.let { AccountTile(it) } }) { asking = Picking.ACCOUNT }
            RowDivider(64.dp)
            PickRow(text(R.string.m_transfer_to), toAccount?.name ?: text(R.string.settlements_field_pick), { if (toAccount != null) AccountTile(toAccount) else MenuTile(R.drawable.ic_arrow_forward, Hue.SLATE) }) { asking = Picking.TO_ACCOUNT }
            RowDivider(64.dp)
            PickRow(text(R.string.tx_field_date), dayShort(LocalDate.parse(day)), { MenuTile(R.drawable.ic_event, Hue.TEAL) }) { asking = Picking.DATE }
        } else GroupCard {
            val category = book.category(categoryId)
            ListRow(
                category?.path ?: text(R.string.tx_noCategory), leading = { IconTile(category?.look ?: NO_CATEGORY) }, chevron = true, onClick = { asking = Picking.CATEGORY },
                subtitle = if (!chosen && category != null) text(R.string.m_category_byDescription) else null,
            )
            RowDivider(72.dp)
            if (!theirs) {
                // The server moves no line away from a joint Account.
                if (line != null && account?.householdId != null && accountId == line.accountId) ListRow(account.name, leading = { AccountTile(account) })
                else PickRow(account?.name ?: text(R.string.tx_field_account), "", { account?.let { AccountTile(it) } }) { asking = Picking.ACCOUNT }
                RowDivider(64.dp)
            }
            PickRow(text(R.string.tx_field_date), dayShort(LocalDate.parse(day)), { MenuTile(R.drawable.ic_event, Hue.TEAL) }) { asking = Picking.DATE }
            if (!theirs && account?.householdId == null) for (household in book.shareable(sharedWith)) {
                RowDivider(64.dp)
                ShareRow(household, sharedWith == household.id) { on ->
                    sharedWith = household.id.takeIf { on }
                    // Its categories are not those of the User: only the same default one follows.
                    categoryId = known.sameCategory(categoryId, home(account, sharedWith))
                    chosen = chosen && categoryId != null
                }
            }
            if (joint != null) {
                RowDivider(64.dp)
                val title = text(R.string.tx_personalCharge)
                val name = if (charged == null) text(R.string.m_none) else book.members[joint]?.firstOrNull { it.userId == charged }?.displayName ?: "?"
                val tile = @Composable { MenuTile(R.drawable.ic_person, Hue.VIOLET) }
                if (keepsCharge) ListRow(title, leading = tile, label = true) { Value(name) } else PickRow(title, name, tile) { asking = Picking.CHARGED }
            }
        }
        if (kind != Kind.TRANSFER && joint != null && (charged != null || keepsCharge)) {
            Footnote(text(if (charged == null) R.string.m_tx_recorderOnly else if (keepsCharge) R.string.tx_personalCharge_adminOnly else R.string.tx_personalCharge_hint))
        }
        if (exchanged) OutlinedTextField(
            received, { received = it }, Modifier.fillMaxWidth(), label = { Text(text(R.string.m_transfer_received)) }, suffix = { Text(toAccount!!.currency) }, singleLine = true, shape = RoundedCornerShape(16.dp),
            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
        )
        OutlinedTextField(
            description, { description = it }, Modifier.fillMaxWidth(), label = { Text(text(R.string.tx_field_description)) }, singleLine = true, shape = RoundedCornerShape(16.dp),
            keyboardOptions = KeyboardOptions(KeyboardCapitalization.Sentences, imeAction = ImeAction.Next),
        )
        OutlinedTextField(note, { note = it }, Modifier.fillMaxWidth(), label = { Text(text(R.string.tx_field_note)) }, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Sentences))
    }
    when (asking) {
        Picking.ACCOUNT -> AccountSheet(if (line == null) accounts else accounts.filter { it.currency == line.amount.currency }, accountId, { asking = null }) { picked ->
            if (picked?.householdId != account?.householdId) { if (picked?.householdId != null) sharedWith = null; categoryId = known.sameCategory(categoryId, home(picked, sharedWith)); chosen = chosen && categoryId != null; charged = null }
            accountId = picked?.id
        }
        Picking.TO_ACCOUNT -> AccountSheet(accounts.filter { it.id != accountId }, toAccountId, { asking = null }) { toAccountId = it?.id }
        Picking.CATEGORY -> CategorySheet(householdId, categoryId, { asking = null }, suggestions?.let { listOfNotNull(it.suggestion) + it.alternatives }.orEmpty().map { it.categoryId }, income = kind == Kind.INCOME, removable = true) { categoryId = it; chosen = true }
        Picking.CHARGED -> ChoiceSheet(text(R.string.tx_personalCharge), { asking = null }) {
            Rows(listOf(null) + book.members[joint].orEmpty(), inset = 16.dp) { member ->
                ListRow(member?.displayName ?: text(R.string.m_none), onClick = { asking = null; charged = member?.userId }) { if (member?.userId == charged) Chosen() }
            }
        }
        Picking.DATE -> DateDialog(LocalDate.parse(day), { asking = null }) { day = it.toString() }
        null -> {}
    }
}

@Composable
fun ShareRow(household: Household, on: Boolean, enabled: Boolean = true, leading: Boolean = true, onChange: (Boolean) -> Unit) =
    SwitchRow(text(R.string.tx_select_shareWith, "household" to household.name), on, enabled, leading = if (leading) ({ MenuTile(R.drawable.ic_group, Hue.VIOLET) }) else null, onChange = onChange)

/** The line as it is, to send back with one thing changed. */
fun Transaction.input() = TransactionInput(accountId, amount, date, description, householdId, shared, personalChargeUserId, categoryId, note, tags)
