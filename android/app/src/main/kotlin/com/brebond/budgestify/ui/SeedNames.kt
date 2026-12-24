package com.brebond.budgestify.ui

import android.content.Context
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Category

/** The default categories by their key: each client writes them in its own language. */
private val SEED_NAMES = mapOf(
    "housing" to R.string.category_seed_housing,
    "rent" to R.string.category_seed_rent,
    "utilities" to R.string.category_seed_utilities,
    "internet_phone" to R.string.category_seed_internet_phone,
    "food" to R.string.category_seed_food,
    "groceries" to R.string.category_seed_groceries,
    "restaurants" to R.string.category_seed_restaurants,
    "transport" to R.string.category_seed_transport,
    "fuel" to R.string.category_seed_fuel,
    "public_transport" to R.string.category_seed_public_transport,
    "health" to R.string.category_seed_health,
    "insurance" to R.string.category_seed_insurance,
    "leisure" to R.string.category_seed_leisure,
    "subscriptions" to R.string.category_seed_subscriptions,
    "travel" to R.string.category_seed_travel,
    "shopping" to R.string.category_seed_shopping,
    "income" to R.string.category_seed_income,
    "salary" to R.string.category_seed_salary,
    "other" to R.string.category_seed_other,
    "bank_fees" to R.string.category_seed_bank_fees,
    "education" to R.string.category_seed_education,
    "cash" to R.string.category_seed_cash,
    "groceries/bakery" to R.string.category_seed_groceries_bakery,
    "groceries/butcher" to R.string.category_seed_groceries_butcher,
    "groceries/alcohol" to R.string.category_seed_groceries_alcohol,
    "groceries/convenience" to R.string.category_seed_groceries_convenience,
    "restaurants/fast_food" to R.string.category_seed_restaurants_fast_food,
    "restaurants/cafe" to R.string.category_seed_restaurants_cafe,
    "restaurants/bar" to R.string.category_seed_restaurants_bar,
    "transport/parking" to R.string.category_seed_transport_parking,
    "transport/taxi" to R.string.category_seed_transport_taxi,
    "transport/car_repair" to R.string.category_seed_transport_car_repair,
    "transport/car_rental" to R.string.category_seed_transport_car_rental,
    "health/pharmacy" to R.string.category_seed_health_pharmacy,
    "health/dentist" to R.string.category_seed_health_dentist,
    "health/optician" to R.string.category_seed_health_optician,
    "leisure/sport" to R.string.category_seed_leisure_sport,
    "leisure/cinema" to R.string.category_seed_leisure_cinema,
    "leisure/books" to R.string.category_seed_leisure_books,
    "leisure/games" to R.string.category_seed_leisure_games,
    "travel/hotel" to R.string.category_seed_travel_hotel,
    "travel/flights" to R.string.category_seed_travel_flights,
    "shopping/clothes" to R.string.category_seed_shopping_clothes,
    "shopping/electronics" to R.string.category_seed_shopping_electronics,
    "home/furniture" to R.string.category_seed_home_furniture,
    "home/diy" to R.string.category_seed_home_diy,
    "home/services" to R.string.category_seed_home_services,
    "personal_care/hair" to R.string.category_seed_personal_care_hair,
    "personal_care/beauty" to R.string.category_seed_personal_care_beauty,
    "pets/vet" to R.string.category_seed_pets_vet,
    "education/childcare" to R.string.category_seed_education_childcare,
    "gifts/charity" to R.string.category_seed_gifts_charity,
    "taxes" to R.string.category_seed_taxes,
    "gifts" to R.string.category_seed_gifts,
    "pets" to R.string.category_seed_pets,
    "personal_care" to R.string.category_seed_personal_care,
    "home" to R.string.category_seed_home,
)

/** What a category is called here: its own name once a User gave it one, else the default name in the app's language. */
fun Context.categoryName(category: Category): String =
    if (category.nameCustom) category.name else seedName(category.key, category.name)

/** The default category of this [key], in the app's language; [name] when the app does not know it. */
fun Context.seedName(key: String?, name: String): String = SEED_NAMES[key]?.let(::getString) ?: name
