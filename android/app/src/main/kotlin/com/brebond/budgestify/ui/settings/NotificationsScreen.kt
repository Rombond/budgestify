package com.brebond.budgestify.ui.settings

import android.Manifest
import android.content.Intent
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleResumeEffect
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.NotificationPreferences
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.ui.book
import com.brebond.budgestify.ui.components.Footnote
import com.brebond.budgestify.ui.components.GroupCard
import com.brebond.budgestify.ui.components.GroupTitle
import com.brebond.budgestify.ui.components.ListRow
import com.brebond.budgestify.ui.components.LoadedPage
import com.brebond.budgestify.ui.components.MenuTile
import com.brebond.budgestify.ui.components.RowDivider
import com.brebond.budgestify.ui.components.SwitchRow
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.load
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue

private class Alerts(val preferences: NotificationPreferences, val relay: Boolean)

@Composable
fun NotificationsScreen() {
    val act = rememberAct()
    val context = LocalContext.current
    val push = graph().push
    var on by remember { mutableStateOf(push.on && push.allowed) }
    LifecycleResumeEffect(push) {
        on = push.on && push.allowed
        onPauseOrDispose {}
    }
    val turnOn = { act(R.string.notifications_device_on, then = { on = push.on }) { push.turnOn() } }
    val openSystem = { context.startActivity(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)) }
    // Refused for good: the system no longer asks, only its own settings can change it.
    val ask = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { given -> if (given) turnOn() else openSystem() }
    val data = load("notifications") { Alerts(it.notifications.getNotificationPreferences(), it.notifications.listPushDevices().available) }
    // All of them are sent each time: the next change starts from the answer to the last one.
    var saved by remember { mutableStateOf<NotificationPreferences?>(null) }
    LoadedPage(text(R.string.notifications_title), data) { alerts ->
        val now = saved ?: alerts.preferences
        val save = { next: NotificationPreferences -> act { saved = it.notifications.putNotificationPreferences(next) } }
        block("device") {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                GroupCard {
                    SwitchRow(text(R.string.m_notif_here), on, enabled = push.supported && alerts.relay && !act.busy, leading = { MenuTile(R.drawable.ic_notifications, Hue.RED) }) { wanted ->
                        if (!wanted) act(then = { on = false }) { push.turnOff() }
                        else if (push.allowed) turnOn()
                        else if (Build.VERSION.SDK_INT >= 33) ask.launch(Manifest.permission.POST_NOTIFICATIONS) else openSystem()
                    }
                    if (on) {
                        RowDivider()
                        ListRow(text(R.string.notifications_device_test), onClick = { act(R.string.notifications_channels_testSent) { it.notifications.sendTestToPushDevices() } })
                    }
                }
                if (!push.supported) Footnote(text(R.string.m_notif_noBuild)) else if (!alerts.relay) Footnote(text(R.string.m_notif_noRelay))
            }
        }
        block("what") {
            Column {
                GroupTitle(text(R.string.m_notif_when))
                GroupCard {
                    SwitchRow(text(R.string.m_notif_due), now.dueItems, !act.busy) { save(now.copy(dueItems = it)) }
                    RowDivider()
                    SwitchRow(text(R.string.notifications_prefs_capNear), now.capNear == true, !act.busy) { save(now.copy(capNear = it)) }
                    RowDivider()
                    SwitchRow(text(R.string.m_notif_over), now.capOver, !act.busy) { save(now.copy(capOver = it)) }
                    RowDivider()
                    SwitchRow(text(R.string.notifications_prefs_coherence), now.coherence, !act.busy) { save(now.copy(coherence = it)) }
                    RowDivider()
                    SwitchRow(text(R.string.m_notif_bank), now.connections == true, !act.busy) { save(now.copy(connections = it)) }
                }
            }
        }
        block("households") {
            val homes = book.shareable()
            if (homes.isNotEmpty()) Column {
                GroupTitle(text(R.string.notifications_prefs_households))
                GroupCard {
                    homes.forEachIndexed { index, home ->
                        if (index > 0) RowDivider()
                        SwitchRow(home.name, home.id !in now.mutedHouseholdIds, !act.busy) { heard -> save(now.copy(mutedHouseholdIds = if (heard) now.mutedHouseholdIds - home.id else now.mutedHouseholdIds + home.id)) }
                    }
                }
            }
        }
        block("how") { Footnote(text(R.string.m_notif_noAmounts)) }
    }
}
