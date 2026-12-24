package com.brebond.budgestify.ui.household

import com.brebond.budgestify.ui.dayNow
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.apis.LedgerApi.OwnerListTransactions
import com.brebond.budgestify.api.models.Balances
import com.brebond.budgestify.api.models.GuestInput
import com.brebond.budgestify.api.models.Household
import com.brebond.budgestify.api.models.HouseholdInput
import com.brebond.budgestify.api.models.HouseholdKind
import com.brebond.budgestify.api.models.Member
import com.brebond.budgestify.api.models.SettlementStatus
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.canManage
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Amount
import com.brebond.budgestify.ui.components.Avatar
import com.brebond.budgestify.ui.components.CardShape
import com.brebond.budgestify.ui.components.Choice
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.DateDialog
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.GroupTitle
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MainButton
import com.brebond.budgestify.ui.components.MenuTile
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.ui.components.Notice
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.largeText
import com.brebond.budgestify.ui.components.title
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.shortDate
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.transactions.LoadMore
import com.brebond.budgestify.ui.transactions.paged
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate

private const val MOST = 200

/** What a trip cost and between which dates, from all its [lines]. */
private class TripSummary(val household: Household, val lines: List<Transaction>, val people: Int) {
    /** By currency, the most used first: the server gives no total, and nothing is converted here. */
    val spent: List<Money> = lines.map { it.amount }.groupBy(Money::currency).values.sortedByDescending { it.size }.map { -it.reduce(Money::plus) }
    val first = lines.minOfOrNull { it.date }?.let(LocalDate::parse)
    val last = lines.maxOfOrNull { it.date }?.let(LocalDate::parse)
}

private suspend fun summary(api: Api, trip: Household): TripSummary = coroutineScope {
    val people = async { api.sharers(trip.id).size }
    val read = paged(Int.MAX_VALUE) { api.ledger.listTransactions(householdId = trip.id, owner = OwnerListTransactions.SHARED, excludeTransfers = true, cursor = it, limit = MOST) }
    TripSummary(trip, read.lines, people.await())
}

@Composable
private fun TripSummary.about(): String {
    val dates = if (first == null || last == null) null else if (first == last) shortDate(first) else text(R.string.m_trip_dates, "from" to shortDate(first), "to" to shortDate(last))
    return listOfNotNull(dates, text(R.string.m_trip_people, "count" to people)).joinToString(" · ")
}

@Composable
private fun TripSummary.spentText(): String? = if (spent.isEmpty()) null else listed(spent.map { it.text() })

@Composable
fun TripsScreen() {
    val navigator = LocalNavigator.current
    val create = { navigator.open(Route.NewHousehold(trip = true)) }
    val data = load("trips") { api -> coroutineScope { api.ledger.listHouseholds().filter { it.kind == HouseholdKind.TRIP }.map { async { summary(api, it) } }.awaitAll() } }
    LoadedPage(text(R.string.m_household_trips), data, actions = { ActionIcon(R.drawable.ic_add, text(R.string.m_trip_new), create) }) { trips ->
        val (past, current) = trips.partition { it.household.archived }
        if (trips.isEmpty()) block("none") { Message(R.drawable.ic_flight, Hue.TEAL, text(R.string.m_trip_none), text(R.string.m_trip_how), text(R.string.m_trip_new), create) }
        for (trip in current) block(trip.household.id) {
            val colors = Hue.TEAL.colors
            Surface({ navigator.open(Route.Trip(trip.household.id)) }, Modifier.fillMaxWidth(), shape = CardShape, color = colors.background, contentColor = colors.ink) {
                Column(Modifier.padding(20.dp)) {
                    Icon(painterResource(R.drawable.ic_flight), null, Modifier.padding(bottom = 16.dp))
                    Text(trip.household.name, style = MaterialTheme.typography.titleLarge)
                    Text(trip.about(), style = MaterialTheme.typography.bodyMedium)
                    trip.spentText()?.let { Text(text(R.string.m_trip_spent, "amount" to it), Modifier.padding(top = 12.dp), style = MaterialTheme.typography.titleMedium) }
                }
            }
        }
        if (past.isNotEmpty()) block("past") {
            Column {
                GroupTitle(text(R.string.m_trip_past))
                Rows(past, inset = 64.dp) { trip ->
                    ListRow(trip.household.name, subtitle = trip.about(), leading = { MenuTile(R.drawable.ic_flight, Hue.BLUE) }, chevron = true, onClick = { navigator.open(Route.Trip(trip.household.id)) }) { Column(horizontalAlignment = if (largeText) Alignment.Start else Alignment.End) { trip.spent.forEach { Amount(it) } } }
                }
            }
        }
        if (trips.isNotEmpty()) block("how") { Footnote(text(R.string.m_trip_how)) }
    }
}

private class TripData(val summary: TripSummary, val balances: Balances, val sharers: List<Sharer>, val guests: Set<String>, val payers: Map<String, String>)

@Composable
fun TripScreen(householdId: String) {
    val navigator = LocalNavigator.current
    val act = rememberAct()
    var adding by rememberTyped("adding") { mutableStateOf(false) }
    var removing by remember { mutableStateOf<Sharer?>(null) }
    var ending by remember { mutableStateOf(false) }
    var opened by remember { mutableStateOf<Member?>(null) }
    val admin = LocalBook.current.state.value?.canManage(householdId) == true
    var pages by rememberSaveable { mutableIntStateOf(1) }
    val data = load("trip/$householdId") { api ->
        coroutineScope {
            val balances = async { api.sharing.getBalances(householdId) }
            val guests = async { api.sharing.listGuests(householdId).map { it.id }.toSet() }
            val sharers = async { api.sharers(householdId) }
            val summary = summary(api, api.ledger.getHousehold(householdId))
            // Who paid: said on the line when it is not the Account's User.
            val payers = summary.lines.take(20).map { line -> async { line.id to (api.sharing.getTransactionSharing(line.id).paidByMemberId ?: line.ownerUserId) } }.awaitAll()
            TripData(summary, balances.await(), sharers.await(), guests.await(), payers.mapNotNull { (id, who) -> who?.let { id to it } }.toMap())
        }
    }
    val household = data.state.value?.summary?.household
    LoadedPage(household?.name ?: text(R.string.m_trip_title), data, actions = {
        if (household?.archived == false) ActionIcon(R.drawable.ic_add, text(R.string.tx_new)) { navigator.open(Route.NewTransaction(householdId = householdId)) }
        if (admin) ActionIcon(R.drawable.ic_edit, text(R.string.accounts_edit)) { navigator.open(Route.EditHousehold(householdId)) }
    }) { trip ->
        val balances = trip.balances
        block("balance") {
            val net = balances.members.firstOrNull { it.memberId == book.me.id }?.net
            GroupCard(color = MaterialTheme.colorScheme.primary) {
                Column(Modifier.padding(20.dp)) {
                    val on = MaterialTheme.colorScheme.onPrimary
                    Text(text(if (net == null || net.minor == 0L) (if (balances.suggestions.isEmpty()) R.string.m_household_settled else R.string.m_trip_even) else if (net.isNegative) R.string.m_trip_youOwe else R.string.m_trip_owed), color = on)
                    if (net != null && net.minor != 0L) Text(net.abs().text(), style = MaterialTheme.typography.displaySmall, color = on)
                    trip.summary.spentText()?.let { Text(text(R.string.m_trip_spent, "amount" to it), Modifier.padding(top = 8.dp), color = on, style = MaterialTheme.typography.bodyMedium) }
                }
            }
        }
        if (!balances.complete) block("issues") { Issues(balances) }
        if (balances.suggestions.isNotEmpty()) block("debts") {
            val names = names(balances)
            Column {
                SectionTitle(text(R.string.m_trip_who))
                Rows(balances.suggestions) { debt ->
                    val mine = balances.maySettle(householdId, debt.fromMemberId, debt.toMemberId)
                    ListRow(text(R.string.settlements_fromTo, "from" to names[debt.fromMemberId], "to" to names[debt.toMemberId]), chevron = mine, leading = { Avatar(names.plain(debt.fromMemberId), names.index(debt.fromMemberId)) },
                        onClick = if (mine) ({ navigator.open(Route.SettleUp(householdId, debt.fromMemberId, debt.toMemberId)) }) else null) { Amount(debt.amount) }
                }
            }
        }
        if (trip.summary.lines.isNotEmpty()) block("lines") {
            val names = names(balances)
            Column {
                SectionTitle(text(R.string.m_trip_expenses))
                Rows(trip.summary.lines.take(pages * MOST)) { line ->
                    val payer = trip.payers[line.id] ?: book.me.id.takeIf { book.account(line.accountId)?.householdId == null && book.account(line.accountId) != null }
                    val about = if (payer != null) (if (payer == book.me.id) text(R.string.m_trip_paidByYou) else text(R.string.m_trip_paidBy, "name" to names[payer])) else shortDate(LocalDate.parse(line.date))
                    ListRow(line.title(), subtitle = about, leading = { IconTile(book.look(line.categoryId)) }, onClick = { navigator.open(Route.TransactionDetail(line.id)) }) {
                        // A refund takes away from what the trip cost.
                        Amount(-line.amount)
                    }
                }
            }
        }
        if (trip.summary.lines.size > pages * MOST) block("load") { LoadMore { pages++ } }
        block("people") {
            Column {
                SectionTitle(text(R.string.m_trip_participants), action = if (admin) text(R.string.m_household_invite) else null) { navigator.open(Route.Invite(householdId)) }
                GroupCard {
                    trip.sharers.forEachIndexed { index, sharer ->
                        if (index > 0) RowDivider(72.dp)
                        val guest = sharer.id in trip.guests
                        val member = book.members[householdId]?.firstOrNull { it.userId == sharer.id }
                        ListRow(sharer.name, subtitle = if (guest) text(R.string.split_guest) else member?.let { if (it.userId == book.me.id) "${roleName(it.role)} · ${text(R.string.m_household_you)}" else roleName(it.role) }, leading = { Avatar(sharer.name, index) }, chevron = member != null, onClick = member?.let { { opened = it } }) {
                            if (guest && admin) TextButton({ removing = sharer }) { Text(text(R.string.m_remove), color = MaterialTheme.colorScheme.error) }
                        }
                    }
                    if (admin) {
                        RowDivider(72.dp)
                        ListRow(text(R.string.m_trip_addGuest), titleColor = MaterialTheme.colorScheme.primary, onClick = { adding = true })
                    }
                }
            }
        }
        block("more") {
            GroupCard {
                ListRow(text(R.string.m_household_balances), chevron = true, onClick = { navigator.open(Route.Balances(householdId)) })
                RowDivider()
                ListRow(text(R.string.m_household_sharing), chevron = true, onClick = { navigator.open(Route.Sharing(householdId)) })
                RowDivider()
                ListRow(text(R.string.fx_title), chevron = true, onClick = { navigator.open(Route.Rates(householdId)) })
                if (admin) {
                    RowDivider()
                    ListRow(text(if (trip.summary.household.archived) R.string.m_trip_reopen else R.string.m_trip_end), onClick = { ending = true })
                }
            }
        }
    }
    if (adding) ChoiceSheet(text(R.string.m_trip_addGuest), { adding = false }) {
        var name by rememberTyped("name") { mutableStateOf("") }
        var from by rememberTyped("from") { mutableStateOf<String?>(null) }
        OutlinedTextField(name, { name = it.take(100) }, Modifier.fillMaxWidth(), label = { Text(text(R.string.guests_field_name)) }, supportingText = { Text(text(R.string.m_trip_guestHint)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Words))
        SharesFrom(householdId, from) { from = it }
        MainButton(text(R.string.guests_add), { act(R.string.m_trip_guestAdded, then = { adding = false }) { it.sharing.createGuest(householdId, GuestInput(name.trim(), from)) } }, enabled = name.isNotBlank() && !act.busy)
    }
    opened?.let { MemberSheet(householdId, it, { opened = null }, navigator.closing()) }
    removing?.let { guest -> Confirm(text(R.string.m_trip_removeGuest, "name" to guest.name), null, text(R.string.m_remove), { removing = null }) { act(R.string.m_trip_guestRemoved) { it.sharing.removeGuest(householdId, guest.id) } } }
    if (ending && household != null) {
        val archive = { act(R.string.m_household_saved) { it.ledger.updateHousehold(householdId, HouseholdInput(household.name, household.referenceCurrency, timezone = household.timezone, archived = !household.archived)) } }
        if (household.archived) { ending = false; archive() } else Confirm(text(R.string.m_trip_end), text(R.string.m_trip_endBody), text(R.string.m_trip_end), { ending = false }) { archive() }
    }
}

/** Since when someone new shares the expenses of a trip, null for its start; warns when that divides again what was already settled. */
@Composable
fun SharesFrom(householdId: String, from: String?, onChange: (String?) -> Unit) = Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
    val settlements = load("settlements/$householdId") { it.sharing.listSettlements(householdId) }.state.value.orEmpty()
    var picking by remember { mutableStateOf(false) }
    GroupTitle(text(R.string.m_trip_shares))
    Choice(listOf(false to text(R.string.m_trip_sharesAll), true to text(R.string.m_trip_sharesFrom)), from != null) { onChange(if (it) from ?: dayNow().toString() else null) }
    if (from == null) Footnote(text(R.string.m_trip_sharesAllHint))
    else GroupCard { PickRow(text(R.string.m_trip_firstDay), shortDate(LocalDate.parse(from))) { picking = true } }
    if (settlements.any { it.status != SettlementStatus.CANCELLED && (from == null || it.date >= from) }) Notice(R.drawable.ic_warning, text(R.string.guests_reopens))
    if (picking && from != null) DateDialog(LocalDate.parse(from), { picking = false }) { onChange(it.toString()) }
}
