package com.brebond.budgestify.ui

import androidx.annotation.DrawableRes
import androidx.compose.runtime.Immutable
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.AccountIcon
import com.brebond.budgestify.api.models.Category
import com.brebond.budgestify.ui.theme.Hue
import java.text.Collator
import java.text.Normalizer

/** The icon and the hue a category is drawn with, decided by the client as on the web (`category-look.ts`). */
@Immutable
data class Look(@param:DrawableRes val icon: Int, val hue: Hue)

val NO_CATEGORY = Look(R.drawable.ic_help, Hue.SLATE)
val TRANSFER = Look(R.drawable.ic_swap_horiz, Hue.SLATE)
private val UNKNOWN = Look(R.drawable.ic_sell, Hue.SLATE)

private val SEEDED = mapOf(
    "housing" to Look(R.drawable.ic_home, Hue.BLUE),
    "rent" to Look(R.drawable.ic_key, Hue.BLUE),
    "utilities" to Look(R.drawable.ic_bolt, Hue.YELLOW),
    "internet_phone" to Look(R.drawable.ic_wifi, Hue.VIOLET),
    "food" to Look(R.drawable.ic_fastfood, Hue.ORANGE),
    "groceries" to Look(R.drawable.ic_shopping_basket, Hue.GREEN),
    "restaurants" to Look(R.drawable.ic_restaurant, Hue.ORANGE),
    "transport" to Look(R.drawable.ic_directions_car, Hue.RED),
    "fuel" to Look(R.drawable.ic_local_gas_station, Hue.RED),
    "public_transport" to Look(R.drawable.ic_directions_bus, Hue.BLUE),
    "health" to Look(R.drawable.ic_cardiology, Hue.VIOLET),
    "insurance" to Look(R.drawable.ic_verified_user, Hue.TEAL),
    "leisure" to Look(R.drawable.ic_movie, Hue.PINK),
    "subscriptions" to Look(R.drawable.ic_tv, Hue.PINK),
    "travel" to Look(R.drawable.ic_flight, Hue.TEAL),
    "shopping" to Look(R.drawable.ic_shopping_bag, Hue.YELLOW),
    "income" to Look(R.drawable.ic_paid, Hue.YELLOW),
    "salary" to Look(R.drawable.ic_payments, Hue.GREEN),
    "home" to Look(R.drawable.ic_chair, Hue.BLUE),
    "personal_care" to Look(R.drawable.ic_content_cut, Hue.PINK),
    "pets" to Look(R.drawable.ic_pets, Hue.ORANGE),
    "gifts" to Look(R.drawable.ic_redeem, Hue.PINK),
    "taxes" to Look(R.drawable.ic_account_balance, Hue.SLATE),
    "bank_fees" to Look(R.drawable.ic_receipt_long, Hue.SLATE),
    "other" to Look(R.drawable.ic_more_horiz, Hue.SLATE),
    "education" to Look(R.drawable.ic_school, Hue.VIOLET),
    "cash" to Look(R.drawable.ic_handshake, Hue.GREEN),
    "restaurants/cafe" to Look(R.drawable.ic_local_cafe, Hue.ORANGE),
    "transport/car_repair" to Look(R.drawable.ic_build, Hue.RED),
    "leisure/sport" to Look(R.drawable.ic_fitness_center, Hue.PINK),
    "shopping/clothes" to Look(R.drawable.ic_checkroom, Hue.YELLOW),
    "home/diy" to Look(R.drawable.ic_build, Hue.BLUE),
    "education/childcare" to Look(R.drawable.ic_child_care, Hue.VIOLET),
)

/** The beginnings of words (French and English, no accents) that tell what a category is; the first match wins. */
private val WORDS: List<Pair<Regex, Look>> = listOf(
    "cafe|coffee|boulang|baker" to Look(R.drawable.ic_local_cafe, Hue.ORANGE),
    "epicer|grocer|courses|supermarch|marche" to SEEDED.getValue("groceries"),
    "resto|restau|dining|livraison|takeout" to SEEDED.getValue("restaurants"),
    "aliment|food|nourrit" to SEEDED.getValue("food"),
    "loyer|rent$|rents|hypothe|mortgage" to SEEDED.getValue("rent"),
    "electri|energie|energy|hydro|chauffag|heating|gaz$|eau$|water|utilit" to SEEDED.getValue("utilities"),
    "internet|telephon|phone|mobile|cellul|wifi" to SEEDED.getValue("internet_phone"),
    "essence|carbur|fuel|gas$" to SEEDED.getValue("fuel"),
    "bus|metro|train|transit|taxi|uber" to SEEDED.getValue("public_transport"),
    "auto|voiture|car$|cars|parking|stationn|transport" to SEEDED.getValue("transport"),
    "travaux|renov|repair|repar|bricol|entretien|mainten|meuble|furnit" to Look(R.drawable.ic_build, Hue.BLUE),
    "maison|logement|housing|home" to SEEDED.getValue("housing"),
    "chien|chat$|chats|animal|animaux|pet$|pets|veto|veterin" to Look(R.drawable.ic_pets, Hue.ORANGE),
    "enfant|bebe|garderie|creche|daycare|child|kid|baby" to Look(R.drawable.ic_child_care, Hue.PINK),
    "ecole|etude|school|formation|education|tuition" to Look(R.drawable.ic_school, Hue.BLUE),
    "sport|gym|fitness" to Look(R.drawable.ic_fitness_center, Hue.RED),
    "sante|health|pharma|medic|dentist|docteur|doctor" to SEEDED.getValue("health"),
    "assuranc|insuranc" to SEEDED.getValue("insurance"),
    "abonnem|subscri|stream" to SEEDED.getValue("subscriptions"),
    "voyage|vacance|travel|vacation|holiday|hotel" to SEEDED.getValue("travel"),
    "cadeau|gift|noel|don$|dons|donation" to Look(R.drawable.ic_redeem, Hue.PINK),
    "vetement|cloth|linge" to Look(R.drawable.ic_checkroom, Hue.VIOLET),
    "coiff|hair|beaute|beauty|cosmet" to Look(R.drawable.ic_content_cut, Hue.PINK),
    "loisir|leisure|cinema|sortie|jeu|game|hobb|musique|music" to SEEDED.getValue("leisure"),
    "epargn|saving|invest|placem" to Look(R.drawable.ic_savings, Hue.TEAL),
    "impot|tax|frais|fees|banque|bank" to Look(R.drawable.ic_receipt_long, Hue.SLATE),
    "pret$|prets|loan|dette|debt|rembours|refund" to Look(R.drawable.ic_handshake, Hue.TEAL),
    "salaire|salary|paie|payroll|wage" to SEEDED.getValue("salary"),
    "revenu|income|prime|bonus|interet|dividend" to SEEDED.getValue("income"),
    "achat|shopping|magasin" to SEEDED.getValue("shopping"),
).map { (starts, look) -> Regex("(?:^| )(?:${starts.replace("$", "(?= |$)")})") to look }

private val ACCENTS = Regex("\\p{M}")
private val NOT_WORD = Regex("[^a-z0-9]+")

/** Lower case, no accents, words separated by one space: for matching and searching names. */
fun String.plain(): String = Normalizer.normalize(this, Normalizer.Form.NFD).replace(ACCENTS, "").lowercase().replace(NOT_WORD, " ")

fun lookOfName(name: String): Look? = name.plain().let { plain -> WORDS.firstOrNull { it.first.containsMatchIn(plain) }?.second }

/** In the order of the app's language: "Épargne" before "Voyage", which the server, sorting by letter code, does not know. */
fun <T> Iterable<T>.byName(name: (T) -> String): List<T> = sortedWith(compareBy(Collator.getInstance(), name))

/** The categories of a scope as the screens need them: by id, with their look and their path. */
@Immutable
class Categories(tree: List<Category>, private val nameOf: (Category) -> String) {
    class Known(val category: Category, val name: String, val look: Look, val parent: Known?) {
        /** From the top category down to this one. */
        val line: List<Known> get() = parent?.line.orEmpty() + this
        val root get() = line.first()
        val path: String get() = if (parent == null) name else "${parent.path} › $name"
    }

    private val byId = LinkedHashMap<String, Known>()

    init { add(tree, null) }

    private fun add(categories: List<Category>, parent: Known?) {
        for (category in categories.byName(nameOf)) {
            val seeded = category.key?.let { SEEDED[it] }
            val named = lookOfName(category.name)
            val own = if (category.nameCustom) named ?: seeded else seeded ?: named
            val known = Known(category, nameOf(category), own ?: parent?.look ?: UNKNOWN, parent)
            byId[category.id] = known
            add(category.children, known)
        }
    }

    operator fun get(id: String?): Known? = byId[id]
    val all: Collection<Known> get() = byId.values
    private val children by lazy { all.groupBy { it.parent } }
    /** Those right under [parent]; the first level with null. */
    fun under(parent: Known?): List<Known> = children[parent].orEmpty()
    fun look(id: String?): Look = if (id == null) NO_CATEGORY else byId[id]?.look ?: UNKNOWN
}

@DrawableRes
fun AccountIcon.drawable(): Int = when (this) {
    AccountIcon.PIGGY_BANK -> R.drawable.ic_savings
    AccountIcon.CREDIT_CARD -> R.drawable.ic_credit_card
    AccountIcon.HAND_COINS -> R.drawable.ic_handshake
    AccountIcon.BANKNOTE -> R.drawable.ic_payments
    AccountIcon.TRENDING_UP -> R.drawable.ic_trending_up
    AccountIcon.WALLET -> R.drawable.ic_account_balance_wallet
    AccountIcon.CIRCLE_DOLLAR_SIGN -> R.drawable.ic_paid
    AccountIcon.BRIEFCASE -> R.drawable.ic_work
    AccountIcon.HOUSE -> R.drawable.ic_home
    AccountIcon.CAR -> R.drawable.ic_directions_car
    AccountIcon.SHOPPING_CART -> R.drawable.ic_shopping_cart
    AccountIcon.GRADUATION_CAP -> R.drawable.ic_school
    AccountIcon.PLANE -> R.drawable.ic_flight
    AccountIcon.HEART -> R.drawable.ic_favorite
    AccountIcon.GIFT -> R.drawable.ic_redeem
    AccountIcon.COINS -> R.drawable.ic_paid
    AccountIcon.BITCOIN -> R.drawable.ic_currency_bitcoin
    AccountIcon.BUILDING -> R.drawable.ic_apartment
    AccountIcon.STORE -> R.drawable.ic_storefront
    else -> R.drawable.ic_account_balance
}
