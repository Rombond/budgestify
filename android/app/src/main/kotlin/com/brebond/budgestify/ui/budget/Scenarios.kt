package com.brebond.budgestify.ui.budget

import com.brebond.budgestify.api.models.RecurringCharge
import com.brebond.budgestify.api.models.Scenario
import com.brebond.budgestify.api.models.ScenarioInput
import com.brebond.budgestify.api.models.ScenarioLine
import com.brebond.budgestify.api.models.ScenarioLineInput
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.session.ApiException

fun ScenarioLine.input() = ScenarioLineInput(name, kind, amount, schedule, chargeId)

/** The Scenario as it is, to send back with one thing changed. */
fun Scenario.input() = ScenarioInput(name, householdId, removeChargeIds, lines.map { it.input() }, categories)

/** Whether a charge is of the plan the Scenario starts from: the shared ones of its Household, or the User's own. */
fun Scenario.covers(charge: RecurringCharge): Boolean = if (householdId == null) !charge.shared else charge.shared && charge.householdId == householdId

/**
 * Sends the Scenario back with one [change]. An update replaces all of it: it is refused when somebody changed it since it
 * was [opened]. [change] is given it without what no longer counts, which the server would refuse.
 */
suspend fun Api.save(opened: Scenario, change: (Scenario) -> ScenarioInput): Scenario {
    if (budget.getScenario(opened.id) != opened) throw scenarioChanged()
    return budget.updateScenario(opened.id, change(withoutGone(opened)))
}

fun scenarioChanged() = ApiException(409, "scenario_changed", "changed since it was opened")

/** Charges deleted or moved to another plan since, and categories that are gone. */
private suspend fun Api.withoutGone(scenario: Scenario): Scenario {
    val charges = if (scenario.removeChargeIds.isEmpty() && scenario.lines.all { it.chargeId == null }) emptySet()
    else recurring.listRecurringCharges(includeArchived = true).filter(scenario::covers).map { it.id }.toSet()
    val categories = if (scenario.categories.isEmpty()) emptySet() else {
        // The User's own Scenario can set those of their Households too.
        val sets = if (scenario.householdId != null) listOf(scenario.householdId) else listOf(null) + ledger.listHouseholds().map { it.id }
        sets.flatMap { ledger.listCategories(it) }.map { it.id }.toSet()
    }
    return scenario.copy(
        removeChargeIds = scenario.removeChargeIds.filter { it in charges },
        lines = scenario.lines.filter { it.chargeId == null || it.chargeId in charges },
        categories = scenario.categories.filter { it.categoryId in categories },
    )
}
