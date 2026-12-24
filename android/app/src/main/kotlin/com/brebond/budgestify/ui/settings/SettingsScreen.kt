package com.brebond.budgestify.ui.settings

import android.content.Context
import android.content.Intent
import android.icu.util.TimeZone
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.LocalActivity
import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.brebond.budgestify.BuildConfig
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.UpdateMeRequest
import com.brebond.budgestify.app.ThemeChoice
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.ui.LocalBook
import com.brebond.budgestify.ui.budget.Chosen
import com.brebond.budgestify.ui.components.Avatar
import com.brebond.budgestify.ui.components.BottomSheet
import com.brebond.budgestify.ui.components.ChoiceSheet
import com.brebond.budgestify.ui.components.Confirm
import com.brebond.budgestify.ui.components.CurrencySheet
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.FormPage
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.MenuRow
import com.brebond.budgestify.ui.components.MenuTile
import com.brebond.budgestify.ui.components.Page
import com.brebond.budgestify.ui.components.PickRow
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.SwitchRow
import com.brebond.budgestify.ui.components.Value
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.components.currencyName
import com.brebond.budgestify.ui.explanation
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.rememberChanged
import com.brebond.budgestify.ui.rememberTyped
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.theme.LocalPalette
import com.brebond.budgestify.ui.transactions.DangerButton
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch

@Composable
fun SettingsScreen() {
    val graph = graph()
    val navigator = LocalNavigator.current
    val context = LocalContext.current
    val act = rememberAct()
    val settings by graph.settings.values.collectAsStateWithLifecycle()
    val me = LocalBook.current.state.value?.me ?: graph.signedIn?.user ?: return
    val server = graph.signedIn?.serverUrl.orEmpty()
    val banks = load("bank-count") { it.connections.listConnections() }.state.value
    var about by rememberSaveable { mutableStateOf(false) }
    // How many entries typed offline would be lost by signing out.
    var leaving by rememberSaveable { mutableStateOf<Int?>(null) }
    Page(text(R.string.nav_group_settings)) {
        block("me") {
            GroupCard { ListRow(me.displayName, subtitle = server.toUri().host, leading = { Avatar(me.displayName, size = 56.dp) }, chevron = true, onClick = { navigator.open(Route.Profile) }) }
        }
        block("banks") {
            GroupCard { MenuRow(R.drawable.ic_power, Hue.GREEN, text(R.string.bank_title), Route.Banks, banks?.size?.takeIf { it > 0 }?.toString()) }
        }
        block("filing") {
            GroupCard {
                MenuRow(R.drawable.ic_category, Hue.YELLOW, text(R.string.categories_title), Route.CategorySettings)
                RowDivider(64.dp)
                MenuRow(R.drawable.ic_rule, Hue.ORANGE, text(R.string.rules_title), Route.Rules)
                RowDivider(64.dp)
                MenuRow(R.drawable.ic_sell, Hue.TEAL, text(R.string.m_tags_title), Route.Tags)
            }
        }
        block("device") {
            GroupCard {
                MenuRow(R.drawable.ic_notifications, Hue.RED, text(R.string.notifications_title), Route.NotificationSettings)
                RowDivider(64.dp)
                MenuRow(R.drawable.ic_fingerprint, Hue.GREEN, text(R.string.m_settings_lock), Route.Security, text(if (settings.lock) R.string.m_settings_on else R.string.m_settings_off))
                RowDivider(64.dp)
                MenuRow(R.drawable.ic_palette, Hue.BLUE, text(R.string.m_settings_appearance), Route.Appearance, text(settings.theme.label))
                RowDivider(64.dp)
                MenuRow(R.drawable.ic_language, Hue.VIOLET, text(R.string.language_label), locale().getDisplayLanguage(locale()).replaceFirstChar(Char::titlecase)) { context.openLanguages() }
            }
        }
        block("server") {
            GroupCard {
                MenuRow(R.drawable.ic_shield, Hue.SLATE, text(R.string.m_settings_security), Route.Security)
                if (me.isAdmin) {
                    RowDivider(64.dp)
                    MenuRow(R.drawable.ic_group, Hue.SLATE, text(R.string.users_title), Route.Users)
                }
                RowDivider(64.dp)
                MenuRow(R.drawable.ic_dns, Hue.SLATE, text(R.string.m_settings_server)) { about = true }
            }
        }
        block("out") {
            DangerButton(text(R.string.shell_logout)) { graph.scope.launch { leaving = graph.signedIn?.let { graph.outbox.entries(it.owner).first().size } ?: 0 } }
        }
    }
    if (about) ChoiceSheet(text(R.string.m_settings_server), { about = false }) {
        val version = load("version") { graph.sessions.find(server).version }.state.value
        GroupCard {
            ListRow(text(R.string.m_settings_address)) { Value(server) }
            RowDivider()
            ListRow(text(R.string.m_settings_version)) { Value(version ?: "…") }
            RowDivider()
            ListRow(text(R.string.m_settings_app)) { Value(BuildConfig.VERSION_NAME) }
            RowDivider()
            ListRow(text(R.string.m_settings_web), chevron = true, onClick = { CustomTabsIntent.Builder().build().launchUrl(context, server.toUri()) })
        }
        Footnote(text(R.string.m_settings_serverHow))
    }
    leaving?.let { waiting ->
        Confirm(text(R.string.m_settings_leave), if (waiting > 0) text(R.string.m_settings_leaveWaiting, "count" to waiting) else null, text(R.string.shell_logout), { leaving = null }) {
            graph.push.signedOut()
            graph.scope.launch { graph.sessions.logout() }
        }
    }
}

/** The name, and what counts for the User alone: the currency their figures are in, and when a day starts. */
@Composable
fun ProfileScreen() {
    val graph = graph()
    val navigator = LocalNavigator.current
    val act = rememberAct()
    val loaded = LocalBook.current.state
    val me = loaded.value?.me ?: return FormPage(text(R.string.m_profile_title), text(R.string.common_save), {}, enabled = false, busy = loaded.loading, dirty = false) { loaded.error?.let { Footnote(text(it.explanation())) } }
    var name by rememberTyped("name") { mutableStateOf(me.displayName) }
    var currency by rememberTyped("currency") { mutableStateOf(me.currency) }
    var timezone by rememberTyped("timezone") { mutableStateOf(me.timezone) }
    var picksCurrency by rememberTyped("picksCurrency") { mutableStateOf(false) }
    var picksTimezone by rememberTyped("picksTimezone") { mutableStateOf(false) }
    val automatic = text(R.string.m_profile_automatic)
    val save = { act(R.string.m_settings_saved, then = navigator.closing()) { graph.sessions.update(it.auth.updateMe(UpdateMeRequest(name.trim(), me.locale, currency, timezone))) } }
    val changed = rememberChanged(name, currency, timezone)
    FormPage(text(R.string.m_profile_title), text(R.string.common_save), save, changed && name.isNotBlank(), act.busy, changed) {
        OutlinedTextField(name, { name = it.take(100) }, Modifier.fillMaxWidth(), label = { Text(text(R.string.m_settings_name)) }, singleLine = true, shape = RoundedCornerShape(16.dp), keyboardOptions = KeyboardOptions(KeyboardCapitalization.Words))
        GroupCard { ListRow(text(R.string.auth_field_login), label = true) { Value(me.login) } }
        GroupCard {
            PickRow(text(R.string.households_field_referenceCurrency), currency?.let { currencyName(it, locale()) } ?: automatic) { picksCurrency = true }
            RowDivider()
            PickRow(text(R.string.households_timezone_title), timezone?.replace('_', ' ') ?: automatic) { picksTimezone = true }
        }
    }
    if (picksCurrency) CurrencySheet(currency, { picksCurrency = false }, automatic) { currency = it }
    if (picksTimezone) TimezoneSheet(timezone, { picksTimezone = false }, automatic) { timezone = it }
}

/** Every time zone, that of this device first. [automatic] stands for none, given back as null. */
@Composable
private fun TimezoneSheet(selected: String?, onClose: () -> Unit, automatic: String, onPick: (String?) -> Unit) {
    val zones = remember(selected) { listOf(null) + (listOfNotNull(TimeZone.getDefault().id, selected) + TimeZone.getAvailableIDs(TimeZone.SystemTimeZoneType.CANONICAL_LOCATION, null, null).sorted()).distinct() }
    BottomSheet(onClose) {
        Text(text(R.string.households_timezone_title), Modifier.fillMaxWidth().padding(bottom = 16.dp).semantics { heading() }, style = MaterialTheme.typography.titleLarge, textAlign = TextAlign.Center)
        LazyColumn(Modifier.weight(1f, fill = false).padding(horizontal = 16.dp)) {
            items(zones) { zone -> ListRow(zone?.replace('_', ' ') ?: automatic, onClick = { onClose(); onPick(zone) }) { Chosen(zone == selected) } }
        }
    }
}

val ThemeChoice.label get() = when (this) {
    ThemeChoice.LIGHT -> R.string.m_theme_light
    ThemeChoice.DARK -> R.string.m_theme_dark
    ThemeChoice.SYSTEM -> R.string.m_theme_system
}

/** The language of one app is the system's to change since Android 13; before that there is only the phone's. */
private fun Context.openLanguages() {
    val app = "package:$packageName".toUri()
    startActivity(if (Build.VERSION.SDK_INT >= 33) Intent(Settings.ACTION_APP_LOCALE_SETTINGS, app) else Intent(Settings.ACTION_LOCALE_SETTINGS))
}

@Composable
fun AppearanceScreen() {
    val graph = graph()
    val settings by graph.settings.values.collectAsStateWithLifecycle()
    Page(text(R.string.m_settings_appearance)) {
        block("theme") {
            GroupCard {
                Row(Modifier.fillMaxWidth().padding(16.dp).selectableGroup(), Arrangement.SpaceEvenly) {
                    for (choice in ThemeChoice.entries) {
                        val on = settings.theme == choice
                        Column(
                            Modifier.clip(RoundedCornerShape(16.dp)).selectable(on, role = Role.RadioButton) { graph.settings.update { it.copy(theme = choice) } }.padding(8.dp),
                            Arrangement.spacedBy(8.dp), Alignment.CenterHorizontally,
                        ) {
                            Preview(choice, on)
                            Text(text(choice.label), style = MaterialTheme.typography.titleSmall, color = if (on) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface)
                        }
                    }
                }
            }
        }
        block("more") {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                GroupCard {
                    SwitchRow(text(R.string.m_theme_hide), settings.hideAmounts) { on -> graph.settings.update { it.copy(hideAmounts = on) } }
                    RowDivider()
                    SwitchRow(text(R.string.m_theme_dynamic), settings.dynamicColor) { on -> graph.settings.update { it.copy(dynamicColor = on) } }
                }
                Footnote(text(R.string.m_theme_dynamicHint))
            }
        }
    }
}

/** A small screen in the colours of the choice. */
@Composable
private fun Preview(choice: ThemeChoice, on: Boolean) {
    val (back, card) = when (choice) {
        ThemeChoice.LIGHT -> Color(0xFFF2F4F3) to Color.White
        ThemeChoice.DARK -> Color(0xFF0D1210) to Color(0xFF1D2622)
        ThemeChoice.SYSTEM -> Color(0xFF93A69B) to Color(0xFFDCEFE2)
    }
    Surface(shape = RoundedCornerShape(16.dp), color = back, border = BorderStroke(if (on) 3.dp else 1.dp, if (on) MaterialTheme.colorScheme.primary else LocalPalette.current.separator)) {
        Column(Modifier.width(72.dp).padding(10.dp, 18.dp), Arrangement.spacedBy(8.dp)) {
            repeat(3) { Box(Modifier.fillMaxWidth().height(20.dp).background(card, RoundedCornerShape(6.dp))) }
        }
    }
}

private val DELAYS = listOf(0, 60, 300, 900)

/** The rows that lock the app. Turning it on asks to be recognised first: nobody locks themselves out. */
@Composable
fun LockRows() {
    val graph = graph()
    val activity = LocalActivity.current
    val settings by graph.settings.values.collectAsStateWithLifecycle()
    val available = activity != null && graph.lock.available(activity)
    var delaying by rememberSaveable { mutableStateOf(false) }
    SwitchRow(text(R.string.m_security_lock), settings.lock, enabled = available, subtitle = if (available) null else text(R.string.m_security_noLock), leading = { MenuTile(R.drawable.ic_fingerprint, Hue.GREEN) }) { on ->
        if (activity != null) graph.lock.ask(activity) { graph.settings.update { it.copy(lock = on) } }
    }
    if (settings.lock) {
        RowDivider(64.dp)
        MenuRow(R.drawable.ic_schedule, Hue.BLUE, text(R.string.m_security_after), delay(settings.lockAfter)) { delaying = true }
    }
    if (delaying) ChoiceSheet(text(R.string.m_security_after), { delaying = false }) {
        GroupCard {
            DELAYS.forEachIndexed { index, seconds ->
                if (index > 0) RowDivider()
                ListRow(delay(seconds), onClick = { graph.settings.update { it.copy(lockAfter = seconds) }; delaying = false }) { Chosen(settings.lockAfter == seconds) }
            }
        }
    }
}

@Composable
private fun delay(seconds: Int) = if (seconds == 0) text(R.string.m_security_now) else text(R.string.m_security_minutes, "count" to seconds / 60)
