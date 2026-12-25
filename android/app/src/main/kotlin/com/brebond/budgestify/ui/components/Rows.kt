package com.brebond.budgestify.ui.components

import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.Hyphens
import androidx.compose.ui.text.style.LineBreak
import com.brebond.budgestify.ui.nav.Route
import com.brebond.budgestify.ui.nav.LocalNavigator
import androidx.compose.ui.semantics.selected
import androidx.annotation.DrawableRes
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.core.graphics.toColorInt
import com.brebond.budgestify.R
import com.brebond.budgestify.api.models.Account
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.ui.Look
import com.brebond.budgestify.ui.drawable
import com.brebond.budgestify.ui.text
import com.brebond.budgestify.ui.theme.Hue
import com.brebond.budgestify.ui.theme.LocalPalette

val CardShape = RoundedCornerShape(24.dp)

/** Text is so large, or the screen so narrow (the largest display size), that an amount no longer fits beside its title. */
val largeText: Boolean @Composable get() = LocalDensity.current.fontScale >= 1.5f || LocalConfiguration.current.screenWidthDp < 340

/** The title of a row: in large text a word longer than the line is hyphenated, not cut anywhere. */
val rowTitle: TextStyle @Composable get() = MaterialTheme.typography.bodyLarge.let { if (largeText) it.copy(hyphens = Hyphens.Auto, lineBreak = LineBreak.Paragraph) else it }

@Composable
fun GroupCard(modifier: Modifier = Modifier, shape: Shape = CardShape, color: Color = LocalPalette.current.card, content: @Composable ColumnScope.() -> Unit) {
    Surface(modifier.fillMaxWidth(), shape = shape, color = color, contentColor = MaterialTheme.colorScheme.onSurface) { Column(content = content) }
}

/** A card of rows with a line between them. */
@Composable
fun <T> Rows(items: List<T>, modifier: Modifier = Modifier, inset: Dp = 72.dp, row: @Composable (T) -> Unit) {
    GroupCard(modifier) {
        items.forEachIndexed { index, item ->
            if (index > 0) RowDivider(inset)
            row(item)
        }
    }
}

@Composable
fun RowDivider(inset: Dp = 16.dp) = HorizontalDivider(Modifier.padding(start = inset), color = LocalPalette.current.separator)

@Composable
fun SectionTitle(title: String, modifier: Modifier = Modifier, action: String? = null, onAction: () -> Unit = {}) {
    Row(modifier.fillMaxWidth().padding(start = 4.dp, top = 12.dp).heightIn(min = 48.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(title, Modifier.weight(1f).semantics { heading() }, style = MaterialTheme.typography.titleLarge)
        if (action != null) TextButton(onAction) { Text(action) }
    }
}

/** The head of a group of rows: "Hier", "En attente d'envoi". */
@Composable
fun GroupTitle(title: String, modifier: Modifier = Modifier, trailing: String? = null) {
    Row(modifier.fillMaxWidth().padding(start = 8.dp, end = 8.dp, top = 16.dp, bottom = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(title, Modifier.weight(1f).semantics { heading() }, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (trailing != null) Text(trailing, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
fun Footnote(text: String, modifier: Modifier = Modifier, align: TextAlign = TextAlign.Start) =
    Text(text, modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 8.dp), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = align)

@Composable
fun Modifier.chosen(yes: Boolean) = if (yes) background(MaterialTheme.colorScheme.primaryContainer).semantics { selected = true } else this

/**
 * The row every list is made of: what it is on the leading side, title and subtitle, then an amount or a value. With
 * large text the trailing part goes under the title.
 */
@Composable
fun ListRow(
    title: String,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
    subtitleColor: Color = MaterialTheme.colorScheme.onSurfaceVariant,
    titleColor: Color = Color.Unspecified,
    leading: (@Composable () -> Unit)? = null,
    chevron: Boolean = false,
    /** Shown beside this list. */
    selected: Boolean = false,
    /** The title is a short label: when both do not fit, what is trailing is cut, not the title. */
    label: Boolean = false,
    onLongClick: (() -> Unit)? = null,
    onClick: (() -> Unit)? = null,
    trailing: (@Composable () -> Unit)? = null,
) {
    val large = largeText
    Row(
        modifier.fillMaxWidth().chosen(selected)
            .then(if (onClick != null) Modifier.combinedClickable(role = Role.Button, onLongClick = onLongClick, onClick = onClick) else Modifier)
            .heightIn(min = if (subtitle == null) 56.dp else 68.dp)
            .padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (leading != null) {
            leading()
            Spacer(Modifier.width(16.dp))
        }
        Column(if (label && !large && trailing != null) Modifier else Modifier.weight(1f)) {
            Text(title, color = titleColor, style = rowTitle, maxLines = if (large) 3 else 1, overflow = TextOverflow.Ellipsis)
            if (subtitle != null) {
                Text(subtitle, style = MaterialTheme.typography.bodyMedium, color = subtitleColor, maxLines = if (large) 3 else 1, overflow = TextOverflow.Ellipsis)
            }
            if (large && trailing != null) trailing()
        }
        if (!large && trailing != null) {
            Spacer(Modifier.width(12.dp))
            if (label) Box(Modifier.weight(1f), Alignment.CenterEnd) { trailing() } else trailing()
        }
        if (chevron) Chevron()
    }
}

@Composable
fun Chevron() {
    Spacer(Modifier.width(4.dp))
    Icon(painterResource(R.drawable.ic_chevron_right), null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.outline)
}

@Composable
fun Value(text: String) = Text(text, Modifier.widthIn(max = 220.dp), style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = if (largeText) 3 else 1, overflow = TextOverflow.Ellipsis)

/** An amount in a row: an inflow is green and has its sign. [note] goes under it ("Partagé", "Auto"). */
@Composable
fun Amount(money: Money, plus: Boolean = false, note: String? = null, noteColor: Color = MaterialTheme.colorScheme.onSurfaceVariant) {
    Column(horizontalAlignment = if (largeText) Alignment.Start else Alignment.End) {
        Text(
            money.text(plus), maxLines = 1,
            style = MaterialTheme.typography.bodyLarge.copy(fontFeatureSettings = "tnum"),
            color = if (plus && !money.isNegative && !money.isZero) LocalPalette.current.income else Color.Unspecified,
        )
        if (note != null) Text(note, style = MaterialTheme.typography.bodySmall, color = noteColor)
    }
}

/** The square with an icon that says what a line is about. */
@Composable
fun IconTile(look: Look, size: Dp = 40.dp) {
    val hue = look.hue.colors
    Tile(look.icon, hue.background, hue.ink, size, RoundedCornerShape(size * 0.3f))
}

/** The same on the solid colour, for menus. */
@Composable
fun MenuTile(@DrawableRes icon: Int, hue: Hue) = Tile(icon, hue.colors.solid, if (LocalPalette.current.dark) Color(0xFF0D1210) else Color.White, 32.dp, RoundedCornerShape(10.dp))

@Composable
fun AccountTile(account: Account) {
    val color = remember(account.color) { runCatching { Color(account.color.toColorInt()) }.getOrDefault(Color(0xFF7D8B83)) }
    Tile(account.icon.drawable(), color, if (color.luminance() > 0.45f) Color.Black else Color.White, 32.dp, RoundedCornerShape(10.dp))
}

@Composable
private fun Tile(@DrawableRes icon: Int, background: Color, ink: Color, size: Dp, shape: Shape) {
    Box(Modifier.size(size).clip(shape).background(background), Alignment.Center) {
        Icon(painterResource(icon), null, Modifier.size(size * 0.56f), tint = ink)
    }
}

/** A Member's first letter, or the first [letters] of a Security. Two people of a Household never get the same colour next to each other. */
@Composable
fun Avatar(name: String, index: Int = 0, size: Dp = 40.dp, modifier: Modifier = Modifier, letters: Int = 1, hue: Hue = AVATAR_HUES[index % AVATAR_HUES.size]) {
    val colors = hue.colors
    Box(modifier.size(size).clip(CircleShape).background(colors.background), Alignment.Center) {
        Text(name.trim().take(letters).uppercase(), Modifier.clearAndSetSemantics {}, color = colors.ink, style = MaterialTheme.typography.titleMedium)
    }
}

private val AVATAR_HUES = listOf(Hue.GREEN, Hue.VIOLET, Hue.ORANGE, Hue.BLUE, Hue.PINK, Hue.TEAL)

/** A row that opens [route]. */
@Composable
fun MenuRow(@DrawableRes icon: Int, hue: Hue, title: String, route: Route, value: String? = null) {
    val navigator = LocalNavigator.current
    MenuRow(icon, hue, title, value, navigator.shows(route)) { navigator.open(route) }
}

@Composable
fun MenuRow(@DrawableRes icon: Int, hue: Hue, title: String, value: String? = null, selected: Boolean = false, onClick: () -> Unit) =
    ListRow(title, leading = { MenuTile(icon, hue) }, chevron = true, selected = selected, onClick = onClick, trailing = value?.let { { Value(it) } })

/** The bar of a Cap: how much is spent. Its words are always beside it. */
@Composable
fun Bar(share: Float, color: Color, modifier: Modifier = Modifier, height: Dp = 8.dp) {
    Box(modifier.fillMaxWidth().height(height).clip(CircleShape).background(MaterialTheme.colorScheme.surfaceContainerHighest)) {
        if (share > 0) Box(Modifier.fillMaxWidth(share.coerceIn(0.02f, 1f)).height(height).clip(CircleShape).background(color))
    }
}

/** A short line of text with an icon, for a warning inside a page. */
@Composable
fun Notice(@DrawableRes icon: Int, title: String, body: String? = null, hue: Hue = Hue.YELLOW, modifier: Modifier = Modifier, action: (@Composable () -> Unit)? = null) {
    val colors = hue.colors
    GroupCard(modifier, color = colors.background) {
        Row(Modifier.padding(16.dp), horizontalArrangement = Arrangement.spacedBy(16.dp), verticalAlignment = Alignment.CenterVertically) {
            Icon(painterResource(icon), null, tint = colors.ink)
            Column(Modifier.weight(1f)) {
                Text(title, style = MaterialTheme.typography.titleMedium, color = colors.ink)
                if (body != null) Text(body, style = MaterialTheme.typography.bodyMedium, color = colors.ink)
            }
            action?.invoke()
        }
    }
}

fun Modifier.clickableRow(onClick: (() -> Unit)?): Modifier = if (onClick == null) this else clickable(role = Role.Button, onClick = onClick)
