package com.brebond.budgestify.ui

import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.runtime.compositionLocalOf
import com.brebond.budgestify.api.models.Account
import com.brebond.budgestify.api.models.AccountType
import com.brebond.budgestify.api.models.Household
import com.brebond.budgestify.api.models.HouseholdKind
import com.brebond.budgestify.api.models.Member
import com.brebond.budgestify.api.models.RecurringCharge
import com.brebond.budgestify.api.models.Role
import com.brebond.budgestify.api.models.User
import com.brebond.budgestify.session.Api
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope

/** What gives lines their names and looks, read once for every screen: Accounts, categories, Households, charges. */
class Book(
    val me: User,
    val accounts: List<Account>,
    val households: List<Household>,
    val members: Map<String, List<Member>>,
    val charges: List<RecurringCharge>,
    /** By Household id, null for the User's own. */
    private val categories: Map<String?, Categories>,
) {
    fun account(id: String?): Account? = accounts.firstOrNull { it.id == id }
    fun household(id: String?): Household? = households.firstOrNull { it.id == id }
    fun charge(id: String?): RecurringCharge? = charges.firstOrNull { it.id == id }
    fun categories(householdId: String?): Categories = categories[householdId] ?: Categories(emptyList()) { it.name }
    /** The category of [householdId], or of the User with null, that is the same default one as [id]. */
    fun sameCategory(id: String?, householdId: String?): String? {
        val set = categories(householdId)
        if (set[id] != null) return id
        val key = category(id)?.category?.key ?: return null
        return set.all.firstOrNull { it.category.key == key }?.category?.id
    }

    fun category(id: String?): Categories.Known? = if (id == null) null else categories.values.firstNotNullOfOrNull { it[id] }
    fun look(categoryId: String?): Look = if (categoryId == null) NO_CATEGORY else category(categoryId)?.look ?: Look(NO_CATEGORY.icon, NO_CATEGORY.hue)

    /** The Accounts in use. */
    val openAccounts get() = accounts.filterNot { it.archived }
    /** Those a new line or a Transfer can go on: an investment Account is worth its Positions, which only its Operations change. */
    val lineAccounts get() = openAccounts.filter { it.type != AccountType.INVESTMENT }
    val homes get() = households.filter { it.kind == HouseholdKind.HOME && !it.archived }
    /** The Households a line can be shared with: those in use, and [current] whatever it is. */
    fun shareable(current: String? = null) = households.filter { !it.archived || it.id == current }
    val trips get() = households.filter { it.kind == HouseholdKind.TRIP }
    /** The one new amounts are in when nothing else decides. */
    val currency get() = me.currencyIn(households) ?: accounts.firstOrNull()?.currency ?: "CAD"

    companion object {
        suspend fun read(api: Api, context: Context): Book = coroutineScope {
            val me = async { api.auth.getMe() }
            val accounts = async { api.ledger.listAccounts() }
            val charges = async { api.recurring.listRecurringCharges() }
            val own = async { api.ledger.listCategories() }
            val households = api.ledger.listHouseholds()
            val shared = households.map { async { it.id to Categories(api.ledger.listCategories(it.id), context::categoryName) } }
            val members = households.map { async { it.id to api.ledger.listMembers(it.id) } }
            userZone = me.await().zoneIn(households)
            Book(me.await(), accounts.await().byName { it.name }, households.byName { it.name }, members.awaitAll().toMap(), charges.await(), mapOf<String?, Categories>(null to Categories(own.await(), context::categoryName)) + shared.awaitAll())
        }
    }
}

/** The currency of the User's own figures: the one they chose, else that of their oldest home, as for the server. */
fun User.currencyIn(households: List<Household>): String? =
    currency ?: oldestHome(households)?.referenceCurrency

/** What the User did not choose for themself comes from there. */
fun oldestHome(households: List<Household>) = households.filter { it.kind == HouseholdKind.HOME && !it.archived }.minWithOrNull(compareBy({ it.createdAt }, { it.id }))

/** What only the admins of a Household can change; a User's own things are theirs. */
fun Book.canManage(householdId: String?) = householdId == null || members[householdId].orEmpty().any { it.userId == me.id && it.role == Role.ADMIN }

val LocalBook = compositionLocalOf<Loading<Book>> { error("no book") }

/** Only used below a [com.brebond.budgestify.ui.components.LoadedPage], which waits for it. */
val book: Book @Composable get() = checkNotNull(LocalBook.current.state.value)
