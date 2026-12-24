@file:OptIn(ExperimentalMaterial3AdaptiveApi::class)

package com.brebond.budgestify.ui.nav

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
import com.brebond.budgestify.ui.budget.ChargeSuggestionsScreen
import com.brebond.budgestify.ui.budget.ChargesScreen
import com.brebond.budgestify.ui.budget.EditChargeScreen
import com.brebond.budgestify.ui.budget.LeftToLiveScreen
import com.brebond.budgestify.ui.budget.NewCapScreen
import com.brebond.budgestify.ui.household.BalancesScreen
import com.brebond.budgestify.ui.household.HouseholdScreen
import com.brebond.budgestify.ui.household.InviteScreen
import com.brebond.budgestify.ui.household.NewHouseholdScreen
import com.brebond.budgestify.ui.household.SettleUpScreen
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
import com.brebond.budgestify.ui.settings.RulesScreen
import com.brebond.budgestify.ui.settings.SecurityScreen
import com.brebond.budgestify.ui.settings.SettingsScreen
import com.brebond.budgestify.ui.settings.TagLinesScreen
import com.brebond.budgestify.ui.settings.TagsScreen
import com.brebond.budgestify.ui.settings.UsersScreen
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.LocalPalette
import com.brebond.budgestify.ui.transactions.NewTransactionScreen
import com.brebond.budgestify.ui.transactions.ReviewScreen
import com.brebond.budgestify.ui.transactions.TransactionScreen
import com.brebond.budgestify.ui.transactions.TransactionsScreen
import com.brebond.budgestify.ui.wealth.AccountScreen
import com.brebond.budgestify.ui.wealth.CashflowScreen
import com.brebond.budgestify.ui.wealth.EditAccountScreen
import com.brebond.budgestify.ui.wealth.HoldingScreen
import com.brebond.budgestify.ui.wealth.NewOperationScreen
import com.brebond.budgestify.ui.wealth.PortfolioScreen
import com.brebond.budgestify.ui.wealth.ReportsScreen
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
    val book = load("book", Book::read)
    val graph = graph()
    // A phone on its side is wide, but too low for a window over another.
    val wide = windowSize().run { isWidthAtLeastBreakpoint(WindowSizeClass.WIDTH_DP_EXPANDED_LOWER_BOUND) && isHeightAtLeastBreakpoint(WindowSizeClass.HEIGHT_DP_MEDIUM_LOWER_BOUND) }
    val layout = NavigationSuiteScaffoldDefaults.navigationSuiteType(currentWindowAdaptiveInfoV2())
    LaunchedEffect(graph) { graph.push.renewed() }
    LifecycleStartEffect(graph) {
        graph.scope.launch { graph.sendWaiting() }
        onStopOrDispose {}
    }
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
                        CompositionLocalProvider(LocalDensity provides Density(density.density, density.fontScale.coerceAtMost(1.15f))) { Text(text(tab.label), maxLines = 1, overflow = TextOverflow.Ellipsis) }
                    },
                )
            },
            navigationSuiteColors = NavigationSuiteDefaults.colors(
                navigationBarContainerColor = LocalPalette.current.card,
                navigationRailContainerColor = MaterialTheme.colorScheme.background,
            ),
            containerColor = MaterialTheme.colorScheme.background,
            layoutType = if (navigator.current is Form && !wide) NavigationSuiteType.None else layout,
        ) {
            NavDisplay(
                entries = navigator.entries(),
                onBack = navigator::back,
                sceneStrategies = listOfNotNull(if (wide) remember { DialogSceneStrategy<NavKey>() } else null, rememberListDetailSceneStrategy<NavKey>()),
            )
        }
    }
}

/** The screens of the current destination above those of Accueil. Every destination keeps its state while hidden. */
@Composable
private fun Navigator.entries(): List<NavEntry<NavKey>> {
    val decorated = stacks.mapValues { (_, stack) ->
        rememberDecoratedNavEntries(
            backStack = stack,
            entryDecorators = listOf(rememberSaveableStateHolderNavEntryDecorator(), rememberViewModelStoreNavEntryDecorator()),
            entryProvider = screens,
        )
    }
    return if (tab == Tab.HOME) decorated.getValue(Tab.HOME) else decorated.getValue(Tab.HOME) + decorated.getValue(tab)
}

/** A form is a dialog in a wide window; [DialogSceneStrategy] is left out of the others, where it takes the whole screen. */
private val FORM = DialogSceneStrategy.dialog(DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false))

private val screens = entryProvider<NavKey> {
    entry<Route.Home>(metadata = ListDetailSceneStrategy.listPane(Tab.HOME)) { HomeScreen() }
    entry<Route.Upcoming>(metadata = ListDetailSceneStrategy.detailPane(Tab.HOME)) { UpcomingScreen() }
    entry<Route.Due>(metadata = ListDetailSceneStrategy.detailPane(Tab.HOME)) { DueScreen(it) }
    entry<Route.NewTransaction>(metadata = FORM) { NewTransactionScreen(it) }
    entry<Route.Review>(metadata = ListDetailSceneStrategy.detailPane(Tab.HOME)) { ReviewScreen() }
    entry<Route.Transactions>(metadata = ListDetailSceneStrategy.listPane(Tab.TRANSACTIONS)) { TransactionsScreen() }
    entry<Route.TransactionDetail>(metadata = ListDetailSceneStrategy.detailPane(Tab.TRANSACTIONS)) { TransactionScreen(it.id) }
    entry<Route.Budget>(metadata = ListDetailSceneStrategy.listPane(Tab.BUDGET)) { BudgetScreen() }
    entry<Route.LeftToLive>(metadata = ListDetailSceneStrategy.detailPane(Tab.BUDGET)) { LeftToLiveScreen() }
    entry<Route.CapDetail>(metadata = ListDetailSceneStrategy.detailPane(Tab.BUDGET)) { CapScreen(it) }
    entry<Route.NewCap>(metadata = FORM) { NewCapScreen(it) }
    entry<Route.Charges>(metadata = ListDetailSceneStrategy.detailPane(Tab.BUDGET)) { ChargesScreen() }
    entry<Route.ChargeSuggestions>(metadata = ListDetailSceneStrategy.detailPane(Tab.BUDGET)) { ChargeSuggestionsScreen() }
    entry<Route.EditCharge>(metadata = FORM) { EditChargeScreen(it) }
    entry<Route.Wealth>(metadata = ListDetailSceneStrategy.listPane(Tab.WEALTH)) { WealthScreen() }
    entry<Route.AccountDetail>(metadata = ListDetailSceneStrategy.detailPane(Tab.WEALTH)) { AccountScreen(it.id) }
    entry<Route.EditAccount>(metadata = FORM) { EditAccountScreen(it) }
    entry<Route.Portfolio>(metadata = ListDetailSceneStrategy.detailPane(Tab.WEALTH)) { PortfolioScreen() }
    entry<Route.Holding>(metadata = ListDetailSceneStrategy.detailPane(Tab.WEALTH)) { HoldingScreen(it.securityId) }
    entry<Route.NewOperation>(metadata = FORM) { NewOperationScreen(it) }
    entry<Route.ContributionRoom>(metadata = ListDetailSceneStrategy.detailPane(Tab.WEALTH)) { RoomScreen() }
    entry<Route.Cashflow>(metadata = ListDetailSceneStrategy.detailPane(Tab.WEALTH)) { CashflowScreen() }
    entry<Route.Reports>(metadata = ListDetailSceneStrategy.detailPane(Tab.WEALTH)) { ReportsScreen() }
    entry<Route.Scenarios>(metadata = ListDetailSceneStrategy.detailPane(Tab.BUDGET)) { ScenariosScreen() }
    entry<Route.Scenario>(metadata = ListDetailSceneStrategy.detailPane(Tab.BUDGET)) { ScenarioScreen(it.id) }
    entry<Route.ScenarioLine>(metadata = FORM) { ScenarioLineScreen(it) }
    entry<Route.Household>(metadata = ListDetailSceneStrategy.listPane(Tab.HOUSEHOLD)) { HouseholdScreen() }
    entry<Route.Balances>(metadata = ListDetailSceneStrategy.detailPane(Tab.HOUSEHOLD)) { BalancesScreen(it.householdId) }
    entry<Route.SettleUp>(metadata = FORM) { SettleUpScreen(it) }
    entry<Route.Sharing>(metadata = ListDetailSceneStrategy.detailPane(Tab.HOUSEHOLD)) { SharingScreen(it.householdId) }
    entry<Route.Invite>(metadata = ListDetailSceneStrategy.detailPane(Tab.HOUSEHOLD)) { InviteScreen(it.householdId) }
    entry<Route.NewHousehold>(metadata = FORM) { NewHouseholdScreen(it) }
    entry<Route.Trips>(metadata = ListDetailSceneStrategy.detailPane(Tab.HOUSEHOLD)) { TripsScreen() }
    entry<Route.Trip>(metadata = ListDetailSceneStrategy.detailPane(Tab.HOUSEHOLD)) { TripScreen(it.householdId) }
    entry<Route.Split>(metadata = FORM) { SplitScreen(it) }
    entry<Route.Settings> { SettingsScreen() }
    entry<Route.Banks> { BanksScreen() }
    entry<Route.CategorySettings> { CategoriesScreen() }
    entry<Route.Rules> { RulesScreen() }
    entry<Route.EditRule>(metadata = FORM) { EditRuleScreen(it) }
    entry<Route.Tags> { TagsScreen() }
    entry<Route.TagLines> { TagLinesScreen(it.tag) }
    entry<Route.NotificationSettings> { NotificationsScreen() }
    entry<Route.Appearance> { AppearanceScreen() }
    entry<Route.Security> { SecurityScreen() }
    entry<Route.Users> { UsersScreen() }
}
