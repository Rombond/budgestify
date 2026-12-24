package com.brebond.budgestify.ui

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.brebond.budgestify.api.models.Household
import com.brebond.budgestify.api.models.User
import java.time.LocalDate
import java.time.YearMonth
import java.time.ZoneId

/**
 * Where the User's days begin and end (docs/adr/0020), as for the server: a phone abroad must not change the month of a
 * budget. Known once the [Book] is read, and kept for the next start; until then the phone's.
 */
var userZone: String? by mutableStateOf(null)

fun dayNow(): LocalDate = LocalDate.now(zone(userZone))
fun monthNow(): YearMonth = YearMonth.now(zone(userZone))

/** What a Household does together, a Settlement for one, is on its own day. */
fun Household.dayNow(): LocalDate = LocalDate.now(zone(timezone))

fun User.zoneIn(households: List<Household>): String? = timezone ?: oldestHome(households)?.timezone

private fun zone(name: String?): ZoneId = name?.let { runCatching { ZoneId.of(it) }.getOrNull() } ?: ZoneId.systemDefault()
