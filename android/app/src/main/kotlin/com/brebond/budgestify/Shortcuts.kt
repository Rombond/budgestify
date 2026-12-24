package com.brebond.budgestify

import android.content.Context
import android.content.Intent
import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.core.content.pm.ShortcutInfoCompat
import androidx.core.content.pm.ShortcutManagerCompat
import androidx.core.graphics.drawable.IconCompat
import com.brebond.budgestify.ui.nav.Opened

/** What a long press on the app's icon offers. Set at each opening, in the language of the moment. */
fun setShortcuts(context: Context) {
    fun shortcut(event: String, @StringRes label: Int, @DrawableRes icon: Int) = ShortcutInfoCompat.Builder(context, event)
        .setShortLabel(context.getString(label))
        .setIcon(IconCompat.createWithResource(context, icon))
        .setIntent(Intent(context, MainActivity::class.java).setAction(Intent.ACTION_VIEW).putExtra(Opened.EXTRA, event))
        .build()
    ShortcutManagerCompat.setDynamicShortcuts(
        context,
        listOf(
            shortcut(Opened.NEW_TRANSACTION, R.string.tx_new, R.drawable.shortcut_add),
            shortcut(Opened.DUE_ITEMS, R.string.due_title, R.drawable.shortcut_event),
        ),
    )
}
