package com.brebond.budgestify.ui.household

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.material3.LocalContentColor
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.brebond.budgestify.R
import com.brebond.budgestify.api.apis.LedgerApi.OwnerListTransactions
import com.brebond.budgestify.api.models.Balances
import com.brebond.budgestify.api.models.Household
import com.brebond.budgestify.api.models.HouseholdKind
import com.brebond.budgestify.api.models.Member
import com.brebond.budgestify.api.models.Role
import com.brebond.budgestify.api.models.SplitKind
import com.brebond.budgestify.api.models.SplitRule
import com.brebond.budgestify.api.models.SuggestedSettlement
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.ui.Book
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.canManage
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.Avatar
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.GroupTitle
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MenuRow
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.TransactionRow
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.dayShort
import com.brebond.budgestify.ui.home.AccountButton
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.percent
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.transactions.Filters
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import java.math.BigDecimal
import java.math.RoundingMode
import java.time.LocalDate

private class HouseholdData(val household: Household, val balances: Balances, val rule: SplitRule, val recent: List<Transaction>)

/** What was read, with nothing in it when the User has no Household yet. */
private class Home(val data: HouseholdData?)

/** The Household the User last looked at, else their first one. */
fun Book.home(chosen: String?): Household? = homes.firstOrNull { it.id == chosen } ?: homes.firstOrNull()

@Composable
fun HouseholdScreen() {
    val navigator = LocalNavigator.current
    val settings = graph().settings
    val chosen by settings.values.collectAsStateWithLifecycle()
    val book = LocalBook.current.state.value
    val id = book?.home(chosen.householdId)?.id
    val data = load("household/${id ?: if (book == null) "?" else "none"}") { api ->
        if (id == null) return@load Home(null)
        coroutineScope {
            val household = async { api.ledger.getHousehold(id) }
            val balances = async { api.sharing.getBalances(id) }
            val rule = async { api.sharing.getHouseholdSplitRule(id) }
            val recent = async { api.ledger.listTransactions(householdId = id, owner = OwnerListTransactions.SHARED, excludeTransfers = true, limit = 3).transactions }
            Home(HouseholdData(household.await(), balances.await(), rule.await(), recent.await()))
        }
    }
    var opened by remember { mutableStateOf<Member?>(null) }
    val value = data.state.value
    if (value != null && value.data == null && book != null) return NoHousehold(data.state.loading)
    LoadedPage(value?.data?.household?.name ?: text(R.string.nav_group_household), data, root = true, actions = {
        val homes = book?.homes.orEmpty()
        if (homes.size > 1) Switch(homes) { household -> settings.update { it.copy(householdId = household.id) } }
        AccountButton()
    }) {
        val home = it.data ?: return@LoadedPage
        val household = home.household
        block("invited", gap = false) { ReceivedInvitations() }
        block("balance") { BalanceCard(household.id, home.balances, members(household.id)) { debt -> navigator.open(Route.SettleUp(household.id, debt.fromMemberId, debt.toMemberId)) } }
        if (home.recent.isNotEmpty()) block("recent") {
            Column {
                SectionTitle(text(R.string.m_household_recent), action = text(R.string.home_seeAll)) { navigator.open(Route.Lines(household.name, Filters(householdId = household.id, shared = true))) }
                Rows(home.recent) { line -> TransactionRow(line, about = dayShort(LocalDate.parse(line.date)), note = null) { navigator.open(Route.TransactionDetail(line.id)) } }
            }
        }
        block("members") {
            val members = members(household.id)
            val admin = members.any { it.userId == com.brebond.budgestify.ui.book.me.id && it.role == Role.ADMIN }
            Column {
                SectionTitle(text(R.string.m_household_members), action = if (admin) text(R.string.m_household_invite) else null) { navigator.open(Route.Invite(household.id)) }
                GroupCard {
                    members.forEachIndexed { index, member ->
                        if (index > 0) RowDivider(72.dp)
                        val role = roleName(member.role)
                        val me = member.userId == com.brebond.budgestify.ui.book.me.id
                        ListRow(member.displayName, subtitle = if (me) "$role · ${text(R.string.m_household_you)}" else role, leading = { Avatar(member.displayName, index) }, chevron = true, onClick = { opened = member }) {
                            home.rule.shareOf(member, members.size)?.let { Value(percent(it)) }
                        }
                    }
                }
            }
        }
        block("more") {
            GroupCard {
                MenuRow(R.drawable.ic_call_split, Hue.VIOLET, text(R.string.m_household_sharing), Route.Sharing(household.id))
                RowDivider(64.dp)
                MenuRow(R.drawable.ic_balance, Hue.GREEN, text(R.string.m_household_balances), Route.Balances(household.id))
                RowDivider(64.dp)
                MenuRow(R.drawable.ic_flight, Hue.TEAL, text(R.string.m_household_trips), Route.Trips)
                RowDivider(64.dp)
                MenuRow(R.drawable.ic_paid, Hue.ORANGE, text(R.string.fx_title), Route.Rates(household.id))
                if (book?.canManage(household.id) == true) {
                    RowDivider(64.dp)
                    MenuRow(R.drawable.ic_tune, Hue.SLATE, text(R.string.m_household_settings), Route.EditHousehold(household.id))
                }
            }
        }
        block("archived", gap = false) { ArchivedHouseholds() }
    }
    if (id != null) opened?.let { MemberSheet(id, it, { opened = null }) }
}

@Composable private fun members(householdId: String): List<Member> = book.members[householdId].orEmpty()

/** What the default rule says a Member pays, as a ratio; null when it depends on the line or on incomes. */
private fun SplitRule.shareOf(member: Member, count: Int): String? = when (kind) {
    SplitKind.EQUAL -> {
        val named = memberIds?.takeIf { it.isNotEmpty() }
        if (named != null && member.userId !in named) "0" else BigDecimal.ONE.divide(BigDecimal(named?.size ?: count), 4, RoundingMode.HALF_UP).toPlainString()
    }
    SplitKind.FIXED_SHARES -> BigDecimal(shares.orEmpty().firstOrNull { it.memberId == member.userId }?.basisPoints ?: 0).movePointLeft(4).toPlainString()
    else -> null
}

@Composable
private fun BalanceCard(householdId: String, balances: Balances, members: List<Member>, onSettle: (SuggestedSettlement) -> Unit) {
    val me = book.me.id
    val names = balances.members.associate { it.memberId to it.name }
    val mine = balances.suggestions.filter { it.fromMemberId == me || it.toMemberId == me }
    // Nothing for the User: what others owe each other must not read as if nobody owed anything.
    val shown = mine.ifEmpty { balances.suggestions.take(1) }
    GroupCard(color = MaterialTheme.colorScheme.primary) {
        CompositionLocalProvider(LocalContentColor provides MaterialTheme.colorScheme.onPrimary) {
            Column(Modifier.padding(20.dp), Arrangement.spacedBy(12.dp)) {
                Row { members.take(5).forEachIndexed { index, member -> Avatar(member.displayName, index, modifier = Modifier.offset(x = (-8 * index).dp)) } }
                if (shown.isEmpty() && balances.complete) Text(text(R.string.m_household_settled), style = MaterialTheme.typography.titleLarge)
                shown.forEachIndexed { index, debt ->
                    val from = names[debt.fromMemberId].orEmpty()
                    val to = names[debt.toMemberId].orEmpty()
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Column(Modifier.weight(1f)) {
                            Text(if (debt.fromMemberId == me) text(R.string.m_household_youOwe, "name" to to) else if (debt.toMemberId == me) text(R.string.m_household_owesYou, "name" to from) else text(R.string.m_household_owes, "name" to from, "other" to to))
                            Text(debt.amount.text(), style = MaterialTheme.typography.headlineMedium)
                        }
                        if (index == 0 && balances.maySettle(householdId, debt.fromMemberId, debt.toMemberId)) Button({ onSettle(debt) }, colors = ButtonDefaults.buttonColors(MaterialTheme.colorScheme.onPrimary, MaterialTheme.colorScheme.primary)) { Text(text(R.string.m_household_settle)) }
                    }
                }
                if (!balances.complete) Text(text(R.string.balances_incomplete_title), style = if (shown.isEmpty()) MaterialTheme.typography.titleLarge else MaterialTheme.typography.bodyMedium)
            }
        }
    }
}

@Composable
private fun Switch(homes: List<Household>, onPick: (Household) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        ActionIcon(R.drawable.ic_expand_more, text(R.string.m_household_switch)) { open = true }
        DropdownMenu(open, { open = false }) {
            homes.forEach { home -> DropdownMenuItem({ Text(home.name) }, { onPick(home); open = false }, leadingIcon = { Icon(painterResource(R.drawable.ic_home), null) }) }
        }
    }
}

@Composable
private fun NoHousehold(refreshing: Boolean) {
    val navigator = LocalNavigator.current
    val graph = graph()
    com.brebond.budgestify.ui.components.Page(text(R.string.nav_group_household), root = true, actions = { AccountButton() }, onRefresh = graph::changed, refreshing = refreshing) {
        block("invited", gap = false) { ReceivedInvitations() }
        block { Message(R.drawable.ic_group, Hue.GREEN, text(R.string.m_household_none), text(R.string.m_household_noneBody), text(R.string.m_household_create), { navigator.open(Route.NewHousehold(trip = false)) }) }
        // Someone invited to a trip only has no home to reach it from.
        block("trips") { GroupCard { MenuRow(R.drawable.ic_flight, Hue.TEAL, text(R.string.m_household_trips), Route.Trips) } }
        block("archived", gap = false) { ArchivedHouseholds() }
    }
}

/** The homes put away. An admin opens one to bring it back. */
@Composable
private fun ArchivedHouseholds() {
    val navigator = LocalNavigator.current
    val book = book
    val archived = book.households.filter { it.kind == HouseholdKind.HOME && it.archived && book.canManage(it.id) }
    if (archived.isNotEmpty()) Column {
        GroupTitle(text(R.string.households_archived_title))
        Rows(archived, inset = 16.dp) { ListRow(it.name, chevron = true, onClick = { navigator.open(Route.EditHousehold(it.id)) }) }
    }
}

/** Joining a Household is always the User's own choice: nothing is shared before they accept. */
@Composable
fun ReceivedInvitations() {
    val act = rememberAct()
    val navigator = LocalNavigator.current
    val settings = graph().settings
    val received = load("my-invitations") { it.ledger.listMyHouseholdInvitations() }.state.value.orEmpty()
    Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
        for (invitation in received) GroupCard(color = MaterialTheme.colorScheme.primaryContainer) {
            ListRow(text(R.string.m_invited_title, "name" to invitation.householdName), subtitle = text(R.string.m_invited_by, "name" to invitation.invitedByName), leading = { Icon(painterResource(R.drawable.ic_mail), null) })
            Row(Modifier.padding(start = 16.dp, end = 16.dp, bottom = 16.dp), Arrangement.spacedBy(12.dp)) {
                val join = {
                    var joined: Household? = null
                    act(R.string.m_invited_joined, then = {
                        joined?.let { new ->
                            val trip = new.kind == HouseholdKind.TRIP
                            if (!trip) settings.update { it.copy(householdId = new.id) }
                            navigator.showJoined(new.id.takeIf { trip })
                        }
                    }) { joined = it.ledger.acceptHouseholdInvitation(invitation.id) }
                }
                Button(join, Modifier.weight(1f), !act.busy) { Text(text(R.string.m_invited_join)) }
                TextButton({ act { it.ledger.declineHouseholdInvitation(invitation.id) } }, Modifier.weight(1f), !act.busy) { Text(text(R.string.m_invited_decline)) }
            }
        }
        if (received.isNotEmpty()) Spacer(Modifier)
    }
}
