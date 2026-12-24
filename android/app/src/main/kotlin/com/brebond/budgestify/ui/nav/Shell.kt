@file:OptIn(ExperimentalMaterial3AdaptiveApi::class)

package com.brebond.budgestify.ui.nav

import androidx.compose.material3.adaptive.layout.PaneScaffoldDirective
import com.brebond.budgestify.ui.userZone
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import com.brebond.budgestify.ui.household.home
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.components.Message
import com.brebond.budgestify.api.models.AccountType
import com.brebond.budgestify.R
import androidx.lifecycle.viewmodel.compose.rememberViewModelStoreOwner
import androidx.lifecycle.viewmodel.compose.LocalViewModelStoreOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.Modifier
import androidx.compose.ui.Alignment
import androidx.compose.runtime.key
import androidx.compose.runtime.getValue
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.material3.adaptive.navigation.BackNavigationBehavior
import androidx.compose.material3.adaptive.layout.calculatePaneScaffoldDirective
import androidx.compose.material3.Surface
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.Box
import androidx.compose.material3.Badge
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.adaptive.ExperimentalMaterial3AdaptiveApi
import androidx.compose.material3.adaptive.navigation3.ListDetailSceneStrategy
import androidx.compose.material3.adaptive.navigation3.rememberListDetailSceneStrategy
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteDefaults
import androidx.compose.material3.adaptive.currentWindowAdaptiveInfoV2
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteScaffold
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteScaffoldDefaults
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteType
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Density
import androidx.compose.ui.window.DialogProperties
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.viewmodel.navigation3.rememberViewModelStoreNavEntryDecorator
import androidx.navigation3.runtime.NavEntry
import androidx.navigation3.runtime.NavKey
import androidx.navigation3.runtime.entryProvider
import androidx.navigation3.runtime.rememberDecoratedNavEntries
import androidx.navigation3.runtime.rememberSaveableStateHolderNavEntryDecorator
import androidx.navigation3.scene.DialogSceneStrategy
import androidx.navigation3.ui.NavDisplay
import androidx.window.core.layout.WindowSizeClass
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.ui.Book
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.budget.ScenarioLineScreen
import com.brebond.budgestify.ui.budget.ScenarioScreen
import com.brebond.budgestify.ui.budget.ScenariosScreen
import com.brebond.budgestify.ui.home.DueScreen
import com.brebond.budgestify.ui.home.HomeScreen
import com.brebond.budgestify.ui.home.UpcomingScreen
import com.brebond.budgestify.ui.budget.BudgetScreen
import com.brebond.budgestify.ui.budget.CapScreen
import com.brebond.budgestify.ui.budget.CashflowScreen
import com.brebond.budgestify.ui.budget.ChargeScreen
import com.brebond.budgestify.ui.budget.ChargeSuggestionsScreen
import com.brebond.budgestify.ui.budget.ChargesScreen
import com.brebond.budgestify.ui.budget.ComparisonScreen
import com.brebond.budgestify.ui.budget.EditChargeScreen
import com.brebond.budgestify.ui.budget.LeftToLiveScreen
import com.brebond.budgestify.ui.budget.NewCapScreen
import com.brebond.budgestify.ui.budget.PlannedScreen
import com.brebond.budgestify.ui.budget.ReportsScreen
import com.brebond.budgestify.ui.household.BalancesScreen
import com.brebond.budgestify.ui.household.EditHouseholdScreen
import com.brebond.budgestify.ui.household.HouseholdScreen
import com.brebond.budgestify.ui.household.InviteScreen
import com.brebond.budgestify.ui.household.NewHouseholdScreen
import com.brebond.budgestify.ui.household.RatesScreen
import com.brebond.budgestify.ui.household.SettleUpScreen
import com.brebond.budgestify.ui.household.SharingHistoryScreen
import com.brebond.budgestify.ui.household.SharingScreen
import com.brebond.budgestify.ui.household.SplitScreen
import com.brebond.budgestify.ui.household.TripScreen
import com.brebond.budgestify.ui.household.TripsScreen
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.settings.AppearanceScreen
import com.brebond.budgestify.ui.settings.BanksScreen
import com.brebond.budgestify.ui.settings.CategoriesScreen
import com.brebond.budgestify.ui.settings.EditRuleScreen
import com.brebond.budgestify.ui.settings.NotificationsScreen
import com.brebond.budgestify.ui.settings.ProfileScreen
import com.brebond.budgestify.ui.settings.RulesScreen
import com.brebond.budgestify.ui.settings.SecurityScreen
import com.brebond.budgestify.ui.settings.SettingsScreen
import com.brebond.budgestify.ui.settings.TagsScreen
import com.brebond.budgestify.ui.settings.UsersScreen
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.LocalPalette
import com.brebond.budgestify.ui.transactions.NewTransactionScreen
import com.brebond.budgestify.ui.transactions.ReviewScreen
import com.brebond.budgestify.ui.transactions.SimilarQuestion
import com.brebond.budgestify.ui.transactions.TransactionScreen
import com.brebond.budgestify.ui.transactions.TransactionsScreen
import com.brebond.budgestify.ui.wealth.AccountScreen
import com.brebond.budgestify.ui.wealth.EditAccountScreen
import com.brebond.budgestify.ui.wealth.HoldingScreen
import com.brebond.budgestify.ui.wealth.NewOperationScreen
import com.brebond.budgestify.ui.wealth.PortfolioScreen
import com.brebond.budgestify.ui.wealth.RoomScreen
import com.brebond.budgestify.ui.wealth.WealthScreen
import com.brebond.budgestify.ui.windowSize
import kotlinx.coroutines.launch

/** The signed-in app: the five destinations, on a bar or a rail by the room there is, and the screens above them. */
@Composable
fun Shell(opened: String?, onOpened: () -> Unit) {
    val navigator = rememberNavigator()
    LaunchedEffect(opened) {
        if (opened != null) navigator.openEvent(opened)
        onOpened()
    }
    val context = LocalContext.current
    val book = load("book/${locale().language}") { Book.read(it, context) }
    val graph = graph()
    LaunchedEffect(userZone) { graph.settings.update { it.copy(zone = userZone) } }
    val invitations = load("my-invitations") { it.ledger.listMyHouseholdInvitations() }.state.value.orEmpty().size
    // A phone on its side is wide, but too low for a window over another.
    val wide = windowSize().run { isWidthAtLeastBreakpoint(WindowSizeClass.WIDTH_DP_EXPANDED_LOWER_BOUND) && isHeightAtLeastBreakpoint(WindowSizeClass.HEIGHT_DP_MEDIUM_LOWER_BOUND) }
    val layout = NavigationSuiteScaffoldDefaults.navigationSuiteType(currentWindowAdaptiveInfoV2())
    val directive = calculatePaneScaffoldDirective(currentWindowAdaptiveInfoV2()).run {
        // Without the focus, which would go to the search field and open the keyboard over the list; copy() cannot say it.
        PaneScaffoldDirective(maxHorizontalPartitions, horizontalPartitionSpacerSize, maxVerticalPartitions, verticalPartitionSpacerSize, defaultPanePreferredWidth, defaultPanePreferredHeight, excludedBounds, shouldAutoFocusCurrentDestination = false)
    }
    LaunchedEffect(graph) { graph.push.renewed() }
    LifecycleStartEffect(graph) {
        graph.scope.launch { graph.sendWaiting() }
        onStopOrDispose {}
    }
    val shown = if (navigator.current is Form && !wide) NavigationSuiteType.None else layout
    CompositionLocalProvider(LocalNavigator provides navigator, LocalBook provides book) {
        NavigationSuiteScaffold(
            navigationSuiteItems = {
                for (tab in Tab.entries) item(
                    selected = navigator.tab == tab,
                    onClick = { navigator.select(tab) },
                    icon = { Icon(painterResource(if (navigator.tab == tab) tab.selected else tab.icon), null) },
                    label = {
                        // Five names side by side: past this size they would be cut, as in the system's own bars.
                        val density = LocalDensity.current
                        val width = LocalConfiguration.current.screenWidthDp
                        val largest = if (width < 480) (width / 411f).coerceAtMost(1f) else 1.15f
                        CompositionLocalProvider(LocalDensity provides Density(density.density, density.fontScale.coerceAtMost(largest))) { Text(text(tab.label), maxLines = 1, overflow = TextOverflow.Ellipsis) }
                    },
                    badge = if (tab != Tab.HOUSEHOLD || invitations == 0) null else ({
                        val label = text(R.string.m_household_invitations, "count" to invitations)
                        Badge { Text("$invitations", Modifier.semantics { contentDescription = label }) }
                    }),
                )
            },
            navigationSuiteColors = NavigationSuiteDefaults.colors(
                navigationBarContainerColor = LocalPalette.current.card,
                navigationRailContainerColor = MaterialTheme.colorScheme.background,
            ),
            containerColor = MaterialTheme.colorScheme.background,
            layoutType = shown,
        ) {
            NavDisplay(
                // The bar already stands above the system's own.
                modifier = if (shown in BARS) Modifier.consumeWindowInsets(WindowInsets.navigationBars.only(WindowInsetsSides.Bottom)) else Modifier,
                entries = navigator.entries(directive.maxHorizontalPartitions > 1, wide),
                onBack = navigator::back,
                sceneStrategies = listOfNotNull(
                    if (wide) remember { DialogSceneStrategy<NavKey>() } else null,
                    rememberListDetailSceneStrategy<NavKey>(backNavigationBehavior = BackNavigationBehavior.PopLatest, directive = directive),
                ),
            )
        }
        SimilarQuestion()
    }
}

private val BARS = setOf(NavigationSuiteType.NavigationBar, NavigationSuiteType.ShortNavigationBarCompact, NavigationSuiteType.ShortNavigationBarMedium)

/** The screens of the current destination above those of Accueil. Every destination keeps its state while hidden. */
@Composable
private fun Navigator.entries(twoPanes: Boolean, wide: Boolean): List<NavEntry<NavKey>> {
    val decorated = stacks.mapValues { (tab, stack) ->
        rememberDecoratedNavEntries(
            backStack = stack,
            entryDecorators = listOf(rememberSaveableStateHolderNavEntryDecorator(), rememberViewModelStoreNavEntryDecorator()),
            entryProvider = { key -> entry(tab, stack, key, twoPanes, wide) },
        )
    }
    return if (tab == Tab.HOME) decorated.getValue(Tab.HOME) else decorated.getValue(Tab.HOME) + decorated.getValue(tab)
}

/** Whether the list this page was opened from is beside it: it then needs no way back. */
val LocalBesideList = compositionLocalOf { false }

/** Of two pages side by side only the one that was opened shows the messages, or they would appear twice. */
val LocalSaysMessages = compositionLocalOf { true }

/** The panes of a destination go together; Settings, opened over one, are a list of their own. */
private fun Navigator.entry(tab: Tab, stack: List<NavKey>, key: NavKey, twoPanes: Boolean, wide: Boolean): NavEntry<NavKey> {
    val screen = screens(key)
    val at = stack.indexOf(key)
    val panes = if (Route.Settings in stack && at >= stack.indexOf(Route.Settings)) "$tab settings" else tab.name
    return when (key) {
        is Form -> NavEntry(key, metadata = DIALOG) { if (wide) FormWindow { screen.Content() } else screen.Content() }
        is ListPage -> NavEntry(key, metadata = ListDetailSceneStrategy.listPane(panes) { Beside(key) }) {
            val beside = if (twoPanes) key.beside() else null
            CompositionLocalProvider(
                LocalNavigator provides remember(this, twoPanes, beside) { of(key, twoPanes, beside) },
                LocalSaysMessages provides !(twoPanes && (beside != null || stack.getOrNull(at + 1) != null)),
            ) { screen.Content() }
        }
        else -> NavEntry(key, metadata = ListDetailSceneStrategy.detailPane(panes)) {
            val afterList = remember { stack.getOrNull(at - 1) is ListPage }
            CompositionLocalProvider(LocalBesideList provides (twoPanes && afterList)) { screen.Content() }
        }
    }
}

/** What is beside a list while nothing was opened from it. */
@Composable
private fun ListPage.beside(): Route? {
    val book = LocalBook.current.state.value
    val household by graph().settings.values.collectAsStateWithLifecycle()
    return when (this) {
        Route.Home -> Route.Upcoming
        Route.Budget -> Route.LeftToLive()
        Route.Wealth -> book?.accounts?.filterNot { it.archived || it.hidden }?.let { all -> all.firstOrNull { it.type != AccountType.INVESTMENT } ?: all.firstOrNull() }?.let { Route.AccountDetail(it.id) }
        Route.Household -> book?.home(household.householdId)?.let { Route.Balances(it.id) }
        Route.Settings -> Route.Banks
        else -> null
    }
}

@Composable
private fun Beside(list: ListPage) {
    val route = list.beside()
    if (route != null) key(route) {
        CompositionLocalProvider(LocalBesideList provides true, LocalViewModelStoreOwner provides rememberViewModelStoreOwner()) { screens(route).Content() }
    } else if (list == Route.Transactions) Box(Modifier.fillMaxSize(), Alignment.Center) {
        Message(R.drawable.ic_receipt_long, Hue.GREEN, text(R.string.nav_transactions), text(R.string.m_tx_pick))
    }
}

/** A form in a wide window: a window over the page, closed by its own cross so that a stray touch loses nothing. */
@Composable
private fun FormWindow(content: @Composable () -> Unit) =
    Surface(Modifier.width(560.dp).fillMaxHeight(0.92f), MaterialTheme.shapes.extraLarge, color = MaterialTheme.colorScheme.background, content = content)

/** Only read by [DialogSceneStrategy], which is left out where a form takes the whole screen. */
private val DIALOG = DialogSceneStrategy.dialog(DialogProperties(dismissOnClickOutside = false, usePlatformDefaultWidth = false))

private val screens = entryProvider<NavKey> {
    entry<Route.Home> { HomeScreen() }
    entry<Route.Upcoming> { UpcomingScreen() }
    entry<Route.Due> { DueScreen(it) }
    entry<Route.NewTransaction> { NewTransactionScreen(it) }
    entry<Route.Review> { ReviewScreen() }
    entry<Route.Transactions> { TransactionsScreen() }
    entry<Route.Lines> { TransactionsScreen(it.title, it.filters) }
    entry<Route.TransactionDetail> { TransactionScreen(it.id) }
    entry<Route.Budget> { BudgetScreen() }
    entry<Route.LeftToLive> { LeftToLiveScreen(it.month) }
    entry<Route.CapDetail> { CapScreen(it) }
    entry<Route.NewCap> { NewCapScreen(it) }
    entry<Route.Charges> { ChargesScreen() }
    entry<Route.ChargeDetail> { ChargeScreen(it.id) }
    entry<Route.ChargeSuggestions> { ChargeSuggestionsScreen() }
    entry<Route.EditCharge> { EditChargeScreen(it) }
    entry<Route.Wealth> { WealthScreen() }
    entry<Route.AccountDetail> { AccountScreen(it.id) }
    entry<Route.EditAccount> { EditAccountScreen(it) }
    entry<Route.Portfolio> { PortfolioScreen() }
    entry<Route.Holding> { HoldingScreen(it) }
    entry<Route.NewOperation> { NewOperationScreen(it) }
    entry<Route.ContributionRoom> { RoomScreen() }
    entry<Route.Cashflow> { CashflowScreen() }
    entry<Route.Reports> { ReportsScreen() }
    entry<Route.Planned> { PlannedScreen(it.householdId) }
    entry<Route.Scenarios> { ScenariosScreen() }
    entry<Route.Scenario> { ScenarioScreen(it.id) }
    entry<Route.ScenarioLine> { ScenarioLineScreen(it) }
    entry<Route.Comparison> { ComparisonScreen(it) }
    entry<Route.Household> { HouseholdScreen() }
    entry<Route.Balances> { BalancesScreen(it.householdId) }
    entry<Route.SettleUp> { SettleUpScreen(it) }
    entry<Route.Sharing> { SharingScreen(it.householdId) }
    entry<Route.Invite> { InviteScreen(it.householdId) }
    entry<Route.NewHousehold> { NewHouseholdScreen(it) }
    entry<Route.EditHousehold> { EditHouseholdScreen(it.householdId) }
    entry<Route.Rates> { RatesScreen(it.householdId) }
    entry<Route.SharingHistory> { SharingHistoryScreen(it.householdId) }
    entry<Route.Trips> { TripsScreen() }
    entry<Route.Trip> { TripScreen(it.householdId) }
    entry<Route.Split> { SplitScreen(it) }
    entry<Route.Settings> { SettingsScreen() }
    entry<Route.Profile> { ProfileScreen() }
    entry<Route.Banks> { BanksScreen() }
    entry<Route.CategorySettings> { CategoriesScreen() }
    entry<Route.Rules> { RulesScreen() }
    entry<Route.EditRule> { EditRuleScreen(it) }
    entry<Route.Tags> { TagsScreen() }
    entry<Route.NotificationSettings> { NotificationsScreen() }
    entry<Route.Appearance> { AppearanceScreen() }
    entry<Route.Security> { SecurityScreen() }
    entry<Route.Users> { UsersScreen() }
}
