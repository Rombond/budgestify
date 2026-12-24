package com.brebond.budgestify.ui.nav

import com.brebond.budgestify.ui.monthNow
import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.navigation3.runtime.NavBackStack
import androidx.navigation3.runtime.NavKey
import androidx.navigation3.runtime.rememberNavBackStack
import com.brebond.budgestify.R
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.transactions.Filters
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.serialization.Serializable

/** A form over the whole window, without the destinations; a dialog where there is room around it. */
interface Form

/** A screen that leads to others: where there is room it stays, and what it opens is shown beside it. */
interface ListPage

/** Every screen of the app and what it is opened with. */
@Serializable
sealed interface Route : NavKey {
    @Serializable data object Home : Route, ListPage
    @Serializable data object Transactions : Route, ListPage
    /** The Transactions behind a figure, under the name of what it is about. */
    @Serializable data class Lines(val title: String, val filters: Filters) : Route
    @Serializable data object Budget : Route, ListPage
    @Serializable data object Wealth : Route, ListPage
    @Serializable data object Household : Route, ListPage

    @Serializable data object Upcoming : Route
    @Serializable data class Due(val chargeId: String, val date: String) : Route
    @Serializable data object Review : Route
    @Serializable data class TransactionDetail(val id: String) : Route
    /** [waiting]: the key of an entry typed offline, to correct it; [transactionId]: a recorded one, to change it. [description] to [categoryId]: what is already known of a new one. */
    @Serializable data class NewTransaction(val accountId: String? = null, val waiting: String? = null, val transactionId: String? = null, val householdId: String? = null, val description: String? = null, val amount: Money? = null, val date: String? = null, val categoryId: String? = null) : Route, Form

    /** Of [month], this one when null. */
    @Serializable data class LeftToLive(val month: String? = null) : Route
    @Serializable data class CapDetail(val categoryId: String, val month: String) : Route
    @Serializable data class NewCap(val month: String, val categoryId: String? = null) : Route, Form
    @Serializable data object Charges : Route
    @Serializable data class ChargeDetail(val id: String) : Route
    @Serializable data class EditCharge(val id: String? = null, val transactionId: String? = null, val suggestion: String? = null) : Route, Form
    @Serializable data object ChargeSuggestions : Route
    @Serializable data object Scenarios : Route
    @Serializable data class Scenario(val id: String) : Route
    /** Changes [chargeId] or the line [lineId] in the Scenario; neither: a new line. */
    @Serializable data class ScenarioLine(val scenarioId: String, val chargeId: String? = null, val lineId: String? = null) : Route, Form
    /** What a Scenario changes in each category of [month]. */
    @Serializable data class Comparison(val scenarioId: String, val month: String) : Route

    @Serializable data class AccountDetail(val id: String) : Route
    @Serializable data class EditAccount(val id: String? = null) : Route, Form
    @Serializable data object Portfolio : Route
    /** Over every Account of the User or of [householdId], or within one Account. */
    @Serializable data class Holding(val securityId: String, val householdId: String? = null, val accountId: String? = null) : Route
    /** With an [operationId] of the Account, corrects it; [last] when it is the only one of the Security under the form. */
    @Serializable data class NewOperation(val accountId: String? = null, val securityId: String? = null, val operationId: String? = null, val last: Boolean = false) : Route, Form
    @Serializable data object ContributionRoom : Route
    @Serializable data object Cashflow : Route
    @Serializable data object Reports : Route
    /** Planned against what happened, in a Household. */
    @Serializable data class Planned(val householdId: String) : Route

    @Serializable data class Balances(val householdId: String) : Route
    /** [toId]: who is paid, when the suggested payment is not the one meant. */
    @Serializable data class SettleUp(val householdId: String, val fromId: String? = null, val toId: String? = null) : Route, Form
    @Serializable data class Sharing(val householdId: String) : Route
    @Serializable data class SharingHistory(val householdId: String) : Route
    /** The Split rule of one Transaction or one Recurring charge. */
    @Serializable data class Split(val householdId: String, val transactionId: String? = null, val chargeId: String? = null) : Route, Form
    @Serializable data class Invite(val householdId: String) : Route
    @Serializable data class NewHousehold(val trip: Boolean) : Route, Form
    @Serializable data class EditHousehold(val householdId: String) : Route, Form
    /** What converts the other currencies into the Household's. */
    @Serializable data class Rates(val householdId: String) : Route
    @Serializable data object Trips : Route
    @Serializable data class Trip(val householdId: String) : Route

    @Serializable data object Settings : Route, ListPage
    @Serializable data object Profile : Route, Form
    @Serializable data object Banks : Route
    @Serializable data object CategorySettings : Route
    @Serializable data object Rules : Route
    /** A new one starts from the Merchant [merchantKey] or the line [transactionId]. */
    @Serializable data class EditRule(val id: String? = null, val householdId: String? = null, val merchantKey: String? = null, val transactionId: String? = null) : Route, Form
    @Serializable data object Tags : Route
    @Serializable data object NotificationSettings : Route
    @Serializable data object Appearance : Route
    @Serializable data object Security : Route
    @Serializable data object Users : Route
}

enum class Tab(val root: Route, @param:StringRes val label: Int, @param:DrawableRes val icon: Int, @param:DrawableRes val selected: Int) {
    HOME(Route.Home, R.string.nav_home, R.drawable.ic_home, R.drawable.ic_home_filled),
    TRANSACTIONS(Route.Transactions, R.string.nav_transactions, R.drawable.ic_swap_horiz, R.drawable.ic_swap_horiz),
    BUDGET(Route.Budget, R.string.m_nav_budget, R.drawable.ic_savings, R.drawable.ic_savings_filled),
    WEALTH(Route.Wealth, R.string.nav_group_wealth, R.drawable.ic_account_balance, R.drawable.ic_account_balance_filled),
    HOUSEHOLD(Route.Household, R.string.nav_group_household, R.drawable.ic_group, R.drawable.ic_group_filled),
}

/**
 * Each destination keeps its own way back; Accueil is under all of them, as Android's back expects. [list] is the page
 * this is handed to when that page is a [ListPage]: what it opens takes the place of what was open beside it.
 */
class Navigator private constructor(private val shown: Shown, val stacks: Map<Tab, NavBackStack<NavKey>>, private val chosen: MutableState<Tab>, private val list: ListPage?, private val twoPanes: Boolean, private val beside: Route?) {
    constructor(shown: Shown, stacks: Map<Tab, NavBackStack<NavKey>>, chosen: MutableState<Tab>) : this(shown, stacks, chosen, null, false, null)

    /** The navigator on screen: turning the phone makes another one, which what was started before must act on. */
    class Shown : ViewModel() {
        internal lateinit var navigator: Navigator
        internal val toTop = MutableSharedFlow<Unit>(extraBufferCapacity = 1)
    }

    /** Asks the first screen of the destination shown to go back to its top. */
    val toTop: SharedFlow<Unit> get() = shown.toTop

    var tab by chosen
        private set
    val stack get() = stacks.getValue(tab)
    val current get() = stack.last()
    val canGoBack get() = stack.size > 1

    /** For the page [list]; with [twoPanes], [beside] is shown next to it while nothing is open. */
    fun of(list: ListPage, twoPanes: Boolean, beside: Route?) = Navigator(shown, stacks, chosen, list, twoPanes, beside)

    fun open(route: Route) {
        if (list != null && route !is Form) {
            val at = stack.indexOfFirst { it == list }
            if (at >= 0) while (stack.lastIndex > at && stack.last() != route) stack.removeAt(stack.lastIndex)
        }
        if (current != route) stack.add(route)
    }

    /** Whether [route] is what is shown beside this list. */
    fun shows(route: Route): Boolean {
        if (!twoPanes) return false
        val at = stack.indexOfFirst { it == list }
        return at >= 0 && (stack.getOrNull(at + 1)?.takeIf { it !is Form } ?: beside) == route
    }

    /** Choosing the current destination again goes back to its first screen, then to the top of it. */
    fun select(tab: Tab) {
        if (this.tab == tab) {
            if (stack.size == 1) shown.toTop.tryEmit(Unit)
            while (stack.size > 1) stack.removeAt(stack.lastIndex)
        }
        this.tab = tab
    }

    /** What a notification or a widget was about: its event, see [Opened]. */
    fun openEvent(event: String) = when {
        event.startsWith(Opened.CAP) -> go(Tab.BUDGET, Route.CapDetail(event.removePrefix(Opened.CAP), monthNow().toString()))
        event.startsWith("cap") || event == "coherence_alert" -> go(Tab.BUDGET, null)
        event.startsWith("due_item") -> go(Tab.HOME, Route.Upcoming)
        event.startsWith("connection") -> go(Tab.HOME, Route.Banks)
        event == Opened.NEW_TRANSACTION -> go(Tab.HOME, Route.NewTransaction())
        event == Opened.LEFT_TO_LIVE -> go(Tab.HOME, Route.LeftToLive())
        else -> {}
    }

    /** Shows what the User just joined: their home, or the trip [tripId]. */
    fun showJoined(tripId: String?) = shown.navigator.go(Tab.HOUSEHOLD, tripId?.let(Route::Trip))

    private fun go(tab: Tab, route: Route?) {
        this.tab = tab
        // Something is being typed there: it is shown again, never thrown away.
        if (stack.any { it is Form }) return
        while (stack.size > 1) stack.removeAt(stack.lastIndex)
        if (route != null) open(route)
    }

    /**
     * Closes the screen shown now, with [under] more below it, once what it asked for is done: by then the User may have
     * left it already, and nothing else must close.
     */
    fun closing(under: Int = 0): () -> Unit {
        val from = tab
        val done = stack.drop(1).takeLast(1 + under)
        return {
            val stack = shown.navigator.stacks.getValue(from)
            for (route in done) stack.lastIndexOf(route).takeIf { it > 0 }?.let(stack::removeAt)
        }
    }

    fun back() {
        if (canGoBack) stack.removeAt(stack.lastIndex) else tab = Tab.HOME
    }
}

/** The extra of the intent that opens the app from a notification (the server's event), a widget or a shortcut. */
object Opened {
    const val EXTRA = "event"
    const val LEFT_TO_LIVE = "left_to_live"
    const val CAPS = "caps"
    /** Followed by the category of the Cap. */
    const val CAP = "one_cap:"
    const val DUE_ITEMS = "due_items"
    const val NEW_TRANSACTION = "new_transaction"
}

@Composable
fun rememberNavigator(): Navigator {
    val stacks = Tab.entries.associateWith { rememberNavBackStack(it.root) }
    val tab = rememberSaveable { mutableStateOf(Tab.HOME) }
    val shown = viewModel { Navigator.Shown() }
    return remember { Navigator(shown, stacks, tab) }.also { shown.navigator = it }
}

val LocalNavigator = staticCompositionLocalOf<Navigator> { error("no navigator") }
val LocalSnackbar = staticCompositionLocalOf { SnackbarHostState() }
