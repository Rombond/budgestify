package com.brebond.budgestify.ui.home

import com.brebond.budgestify.ui.budget.otherCurrencies
import com.brebond.budgestify.ui.dayNow
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.VerticalDivider
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.CapReport
import com.brebond.budgestify.api.models.CapStatus
import com.brebond.budgestify.api.models.DueItem
import com.brebond.budgestify.api.models.HouseholdKind
import com.brebond.budgestify.api.models.LeftToLive
import com.brebond.budgestify.api.models.Transaction
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.Look
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.ActionIcon
import com.brebond.budgestify.ui.components.CapRow
import com.brebond.budgestify.ui.components.DueRow
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.HouseScene
import com.brebond.budgestify.ui.components.IconTile
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.ui.components.Rows
import com.brebond.budgestify.ui.components.SectionTitle
import com.brebond.budgestify.ui.components.TransactionRow
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.dueSoon
import com.brebond.budgestify.ui.components.largeText
import com.brebond.budgestify.ui.dayShort
import com.brebond.budgestify.ui.household.ReceivedInvitations
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.monthName
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.nav.Tab
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.theme.LocalPalette
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import java.time.LocalDate
import java.time.YearMonth

private const val LIMIT = 3

private class HomeData(val month: YearMonth, val leftToLive: LeftToLive, val toReview: Int, val due: List<DueItem>, val caps: List<CapStatus>, val recent: List<Transaction>)

private suspend fun readHome(api: Api): HomeData = coroutineScope {
    val today = dayNow()
    val month = YearMonth.from(today)
    val leftToLive = async { api.budget.getLeftToLive(month.toString()) }
    // The groups also hold possible Transfers, which are not to categorise: the server's count leaves them out.
    val review = async { api.rules.listCategorySuggestions(countOnly = true) }
    // A year back for what is overdue, 30 days ahead for what is coming.
    val due = async { api.recurring.listDueItems(today.minusDays(365).toString(), today.plusDays(30).toString()) }
    val recent = async { api.ledger.listTransactions(limit = LIMIT) }
    val scopes = listOf(null) + api.ledger.listHouseholds().filterNot { it.archived }.map { it.id }
    val caps = scopes.map { async { api.budget.getCapStatus(month.toString(), it) } }.awaitAll()
    HomeData(month, leftToLive.await(), review.await().uncategorised, due.await().next(), caps.flatMap { it.atRisk() }.take(LIMIT), recent.await().transactions)
}

/** The overdue ones first, then what is still to settle, by date. */
private fun List<DueItem>.next(): List<DueItem> {
    val open = setOf(DueItem.State.DUE, DueItem.State.UPCOMING)
    return (filter { it.state == DueItem.State.OVERDUE }.sortedBy { it.date } + filter { it.state in open }.sortedBy { it.date }).take(LIMIT)
}

/** The Caps passed, then those the server says are near, the most used first. */
private fun CapReport.atRisk() = statuses.filter { it.over || it.categoryId in near }.sortedWith(compareByDescending<CapStatus> { it.over }.thenByDescending { it.spent.shareOf(it.cap) })

@Composable
fun HomeScreen() {
    val navigator = LocalNavigator.current
    val home = load("home", ::readHome)
    val name = LocalBook.current.state.value?.me?.displayName
    val hasAccounts = LocalBook.current.state.value?.accounts?.isNotEmpty() == true
    val title = if (name == null || largeText || name.length > 12) text(R.string.m_home_hello) else text(R.string.m_home_helloName, "name" to name)
    LoadedPage(title, home, root = true, actions = { AddButton(); AccountButton() }) { data ->
        val month = data.month
        block("invited", gap = false) { ReceivedInvitations() }
        block("ltl") {
            if (book.accounts.isEmpty()) NoAccount() else LeftToLiveCard(data.leftToLive, month) { navigator.open(Route.LeftToLive()) }
        }
        val unresolved = data.leftToLive.parts.orEmpty().sumOf { it.unresolved }
        if (unresolved > 0) block("unresolved", gap = false) { Footnote(text(R.string.home_ltl_unresolved, "count" to unresolved)) }
        block("warnings", gap = false) { HomeWarnings() }
        if (data.toReview > 0) block("review") {
            GroupCard {
                ListRow(text(R.string.home_review_count, "count" to data.toReview), subtitle = text(R.string.m_home_reviewTime, "minutes" to (data.toReview + 11) / 12),
                    leading = { IconTile(Look(R.drawable.ic_sell, Hue.YELLOW)) }, chevron = true, onClick = { navigator.open(Route.Review) })
            }
        }
        if (hasAccounts || data.due.isNotEmpty()) block("due") {
            Column {
                SectionTitle(text(R.string.due_title), action = text(R.string.home_seeAll)) { navigator.open(Route.Upcoming) }
                if (data.due.isEmpty()) Footnote(text(R.string.home_due_empty))
                else Rows(data.due) { DueRow(it, dueSoon(it)) { navigator.open(Route.Upcoming) } }
            }
        }
        if (data.caps.isNotEmpty()) block("caps") {
            Column {
                SectionTitle(text(R.string.home_caps_heading), action = text(R.string.home_seeAll)) { navigator.select(Tab.BUDGET) }
                Rows(data.caps) { status -> CapRow(status) { navigator.open(Route.CapDetail(status.categoryId, month.toString())) } }
            }
        }
        if (data.recent.isNotEmpty()) block("recent") {
            Column {
                SectionTitle(text(R.string.m_home_recent), action = text(R.string.home_seeAll)) { navigator.select(Tab.TRANSACTIONS) }
                Rows(data.recent) { line -> TransactionRow(line, about = dayShort(LocalDate.parse(line.date)), note = null) { navigator.open(Route.TransactionDetail(line.id)) } }
            }
        }
    }
}

/** At the top of every destination: the settings. */
@Composable
fun AccountButton() {
    val navigator = LocalNavigator.current
    ActionIcon(R.drawable.ic_account_circle, text(R.string.nav_group_settings)) { navigator.open(Route.Settings) }
}

@Composable
fun AddButton() {
    val navigator = LocalNavigator.current
    ActionIcon(R.drawable.ic_add, text(R.string.tx_new)) { navigator.open(Route.NewTransaction()) }
}

/** Nothing can be typed before there is an Account. [onOpen] runs before going to add one. */
@Composable
fun NoAccount(onOpen: () -> Unit = {}) {
    val navigator = LocalNavigator.current
    Message(R.drawable.ic_account_balance, Hue.GREEN, text(R.string.m_home_noAccount), text(R.string.m_home_noAccountBody),
        text(R.string.m_home_connectBank), { onOpen(); navigator.open(Route.Banks) }, text(R.string.m_home_byHand), { onOpen(); navigator.open(Route.EditAccount()) })
}

/** The Left to live over the house: the User's own and their part of each Household added together. */
@Composable
private fun LeftToLiveCard(data: LeftToLive, month: YearMonth, onClick: () -> Unit) {
    val usual = book.currency
    val totals = (data.together ?: data.totals).sortedByDescending { it.currency == usual }
    val main = totals.firstOrNull()
    val dark = LocalPalette.current.dark
    val ink = if (dark) Color(0xFFEFF5F1) else Color(0xFF16241C)
    val own = data.totals.firstOrNull { it.currency == main?.currency }?.leftToLive
    val shared = data.parts.orEmpty().mapNotNull { part ->
        val amount = part.totals.firstOrNull { it.currency == main?.currency }?.leftToLive ?: return@mapNotNull null
        book.household(part.householdId)?.takeIf { !it.archived }?.let { Part(if (it.kind == HouseholdKind.TRIP) R.drawable.ic_flight else R.drawable.ic_home, text(R.string.home_ltl_part, "household" to it.name), amount) }
    }
    val parts = if (own == null || shared.isEmpty()) emptyList() else listOf(Part(R.drawable.ic_person, text(R.string.home_ltl_own), own)) + shared
    // Two parts sit side by side over the hills; more of them, or large text, go below the house instead of hiding it.
    val below = largeText || parts.size > 2
    Surface(onClick, Modifier.fillMaxWidth(), shape = RoundedCornerShape(30.dp), color = LocalPalette.current.card) {
        Column {
            Box(Modifier.heightIn(min = 300.dp)) {
                HouseScene(Modifier.matchParentSize())
                CompositionLocalProvider(LocalContentColor provides ink) {
                    Column(Modifier.fillMaxWidth()) {
                        Column(Modifier.padding(20.dp)) {
                            Row(verticalAlignment = Alignment.CenterVertically) {
                                Text(text(R.string.home_ltl_heading), Modifier.weight(1f), style = MaterialTheme.typography.titleMedium)
                                Icon(painterResource(R.drawable.ic_chevron_right), null)
                            }
                            Text("${monthName(month)} · ${text(R.string.m_home_until, "day" to month.lengthOfMonth())}", style = MaterialTheme.typography.bodyMedium, color = ink.copy(alpha = 0.8f))
                            for (total in totals.ifEmpty { listOf(null) }) {
                                Text(total?.leftToLive?.text() ?: "—", style = if (total == main) MaterialTheme.typography.displaySmall else MaterialTheme.typography.titleLarge)
                            }
                            otherCurrencies(data).forEach { Text(it, style = MaterialTheme.typography.bodySmall, color = ink.copy(alpha = 0.8f)) }
                        }
                        Spacer(Modifier.height(if (below) 172.dp else 116.dp))
                        if (!below && parts.isNotEmpty()) Row(Modifier.padding(12.dp).fillMaxWidth().clip(RoundedCornerShape(20.dp)).background(LocalPalette.current.card.copy(alpha = 0.92f)).height(IntrinsicSize.Min)) {
                            parts.forEachIndexed { index, part ->
                                if (index > 0) VerticalDivider(Modifier.fillMaxHeight().padding(vertical = 12.dp).width(1.dp), color = MaterialTheme.colorScheme.outlineVariant)
                                PartCell(part, Modifier.weight(1f))
                            }
                        }
                    }
                }
            }
            if (below && parts.isNotEmpty()) Column(Modifier.padding(horizontal = 8.dp, vertical = 6.dp)) { parts.forEach { PartCell(it) } }
        }
    }
}

private class Part(val icon: Int, val label: String, val amount: Money)

@Composable
private fun PartCell(part: Part, modifier: Modifier = Modifier) {
    Row(modifier.padding(horizontal = 12.dp, vertical = 10.dp), Arrangement.spacedBy(10.dp), Alignment.CenterVertically) {
        Icon(painterResource(part.icon), null, Modifier.size(22.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
        Column {
            Text(part.label, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(part.amount.text(), style = MaterialTheme.typography.titleMedium, color = MaterialTheme.colorScheme.onSurface)
        }
    }
}
