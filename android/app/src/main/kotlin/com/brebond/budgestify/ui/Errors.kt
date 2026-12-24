package com.brebond.budgestify.ui

import androidx.annotation.StringRes
import com.brebond.budgestify.R
import com.brebond.budgestify.session.ApiException

/** What to tell the User about a failure. The server's code decides, its message is never shown. */
@StringRes
fun Throwable.explanation(): Int = when (this) {
    is ApiException -> refusal(code, reason)
    is java.io.IOException -> R.string.error_network
    else -> R.string.error_generic
}

@StringRes
fun refusal(code: String, reason: String? = null): Int = when (code) {
    "invalid_credentials" -> R.string.error_invalid_credentials
    "login_taken" -> R.string.error_login_taken
    "invitation_required" -> R.string.error_invitation_required
    "invitation_invalid" -> R.string.error_invitation_invalid
    "key_reused" -> R.string.m_waiting_sentMeanwhile
    "bad_request" -> R.string.error_bad_request
    "caps_exist" -> R.string.error_caps_exist
    "forbidden" -> R.string.error_forbidden
    "unauthorized" -> R.string.error_unauthorized
    "oidc_failed" -> R.string.error_oidc_failed
    "oidc_unavailable" -> R.string.error_oidc_unavailable
    "oidc_already_linked" -> R.string.error_oidc_already_linked
    "oidc_no_account" -> R.string.error_oidc_no_account
    "recent_login_required" -> R.string.error_recent_login_required
    "reset_invalid" -> R.string.error_reset_invalid
    "not_found" -> R.string.error_not_found
    "conflict" -> R.string.error_conflict
    "currency_mismatch" -> R.string.error_currency_mismatch
    "login_required" -> R.string.error_login_required
    "connector_unavailable" -> R.string.error_connector_unavailable
    "connector_failed" -> R.string.error_connector_failed
    "sync_in_progress" -> R.string.error_sync_in_progress
    "relink_required" -> R.string.error_relink_required
    "investments_unavailable" -> R.string.error_investments_unavailable
    "positions_from_connector" -> R.string.error_positions_from_connector
    "account_already_linked" -> R.string.error_account_already_linked
    "sync_timeout" -> R.string.error_sync_timeout
    "channels_unavailable" -> R.string.error_channels_unavailable
    "relay_unavailable" -> R.string.error_relay_unavailable
    "channel_failed" -> R.string.error_channel_failed
    "too_many_items" -> R.string.error_too_many_items
    "connector_mismatch" -> R.string.error_connector_mismatch
    // Said by the app itself, see Api.save in budget/Scenarios.kt.
    "scenario_changed" -> R.string.m_scenario_changed
    "balance_not_settled" -> R.string.error_balance_not_settled
    "named_in_rule" -> R.string.error_named_in_rule
    "rule_before_departure" -> R.string.error_rule_before_departure
    "account_move_blocked" -> BLOCKED[reason] ?: R.string.error_account_move_blocked
    "rate_limited" -> R.string.error_rate_limited_later
    else -> R.string.error_generic
}

/** Why an Account cannot change hands, by the reason of the refusal. */
private val BLOCKED = mapOf(
    "shared_lines" to R.string.accounts_move_blocked_shared_lines,
    "personal_charges" to R.string.accounts_move_blocked_personal_charges,
    "matches" to R.string.accounts_move_blocked_matches,
    "recurring_charges" to R.string.accounts_move_blocked_recurring_charges,
    "bank_connection" to R.string.accounts_move_blocked_bank_connection,
    "rules" to R.string.accounts_move_blocked_rules,
    "foreign_lines" to R.string.accounts_move_blocked_foreign_lines,
    "investment_operations" to R.string.accounts_move_blocked_investment_operations,
    "registered_investment" to R.string.accounts_move_blocked_registered_investment,
    "reimbursements" to R.string.accounts_move_blocked_reimbursements,
)
