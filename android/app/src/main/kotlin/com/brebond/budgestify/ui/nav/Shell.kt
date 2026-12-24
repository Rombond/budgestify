@file:OptIn(ExperimentalMaterial3AdaptiveApi::class)

package com.brebond.budgestify.ui.nav

import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.adaptive.ExperimentalMaterial3AdaptiveApi
import androidx.compose.material3.adaptive.navigation3.ListDetailSceneStrategy
import androidx.compose.material3.adaptive.navigation3.rememberListDetailSceneStrategy
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteDefaults
import androidx.compose.material3.adaptive.navigationsuite.NavigationSuiteScaffold
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.lifecycle.viewmodel.navigation3.rememberViewModelStoreNavEntryDecorator
import androidx.navigation3.runtime.NavEntry
import androidx.navigation3.runtime.NavKey
import androidx.navigation3.runtime.entryProvider
import androidx.navigation3.runtime.rememberDecoratedNavEntries
import androidx.navigation3.runtime.rememberSaveableStateHolderNavEntryDecorator
import androidx.navigation3.ui.NavDisplay
import com.brebond.budgestify.ui.Book
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.home.HomeScreen
import com.brebond.budgestify.ui.home.UpcomingScreen
import com.brebond.budgestify.ui.budget.BudgetScreen
import com.brebond.budgestify.ui.budget.LeftToLiveScreen
import com.brebond.budgestify.ui.household.HouseholdScreen
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.settings.SettingsScreen
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.LocalPalette
import com.brebond.budgestify.ui.transactions.TransactionScreen
import com.brebond.budgestify.ui.transactions.TransactionsScreen
import com.brebond.budgestify.ui.wealth.AccountScreen
import com.brebond.budgestify.ui.wealth.WealthScreen

/** The signed-in app: the five destinations, on a bar or a rail by the room there is, and the screens above them. */
@Composable
fun Shell() {
    val navigator = rememberNavigator()
    val book = load("book", Book::read)
    CompositionLocalProvider(LocalNavigator provides navigator, LocalBook provides book) {
        NavigationSuiteScaffold(
            navigationSuiteItems = {
                for (tab in Tab.entries) item(
                    selected = navigator.tab == tab,
                    onClick = { navigator.select(tab) },
                    icon = { Icon(painterResource(if (navigator.tab == tab) tab.selected else tab.icon), null) },
                    label = { Text(text(tab.label), maxLines = 1, overflow = TextOverflow.Ellipsis) },
                )
            },
            navigationSuiteColors = NavigationSuiteDefaults.colors(
                navigationBarContainerColor = LocalPalette.current.card,
                navigationRailContainerColor = MaterialTheme.colorScheme.background,
            ),
            containerColor = MaterialTheme.colorScheme.background,
        ) {
            NavDisplay(
                entries = navigator.entries(),
                onBack = navigator::back,
                sceneStrategies = listOf(rememberListDetailSceneStrategy<NavKey>()),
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

private val screens = entryProvider<NavKey> {
    entry<Route.Home>(metadata = ListDetailSceneStrategy.listPane(Tab.HOME)) { HomeScreen() }
    entry<Route.Upcoming>(metadata = ListDetailSceneStrategy.detailPane(Tab.HOME)) { UpcomingScreen() }
    entry<Route.Transactions>(metadata = ListDetailSceneStrategy.listPane(Tab.TRANSACTIONS)) { TransactionsScreen() }
    entry<Route.TransactionDetail>(metadata = ListDetailSceneStrategy.detailPane(Tab.TRANSACTIONS)) { TransactionScreen(it.id) }
    entry<Route.Budget>(metadata = ListDetailSceneStrategy.listPane(Tab.BUDGET)) { BudgetScreen() }
    entry<Route.LeftToLive>(metadata = ListDetailSceneStrategy.detailPane(Tab.BUDGET)) { LeftToLiveScreen() }
    entry<Route.Wealth>(metadata = ListDetailSceneStrategy.listPane(Tab.WEALTH)) { WealthScreen() }
    entry<Route.AccountDetail>(metadata = ListDetailSceneStrategy.detailPane(Tab.WEALTH)) { AccountScreen(it.id) }
    entry<Route.Household>(metadata = ListDetailSceneStrategy.listPane(Tab.HOUSEHOLD)) { HouseholdScreen() }
    entry<Route.Settings> { SettingsScreen() }
}
