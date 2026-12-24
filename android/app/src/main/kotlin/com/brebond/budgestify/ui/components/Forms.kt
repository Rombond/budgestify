@file:OptIn(ExperimentalMaterial3Api::class)

package com.brebond.budgestify.ui.components

import androidx.activity.compose.BackHandler
import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.exclude
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DatePicker
import androidx.compose.material3.DatePickerDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.rememberDatePickerState
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.OffsetMapping
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.input.TransformedText
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.brebond.budgestify.R
import com.brebond.budgestify.money.Money
import com.brebond.budgestify.session.Api
import com.brebond.budgestify.ui.Act
import com.brebond.budgestify.ui.decimalSeparator
import com.brebond.budgestify.ui.locale
import com.brebond.budgestify.ui.nav.LocalNavigator
import com.brebond.budgestify.ui.nav.LocalSnackbar
import com.brebond.budgestify.ui.rememberAct
import com.brebond.budgestify.ui.text
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneOffset
import java.util.UUID

/** A form over the whole screen: ✕ gives up, [done] saves. Giving up asks first once something was typed ([dirty]). */
@Composable
fun FormPage(title: String, done: String, onDone: () -> Unit, enabled: Boolean, busy: Boolean, dirty: Boolean, content: @Composable ColumnScope.() -> Unit) {
    val navigator = LocalNavigator.current
    var leaving by remember { mutableStateOf(false) }
    val close = { if (dirty) leaving = true else navigator.back() }
    BackHandler(enabled = dirty) { leaving = true }
    Scaffold(
        topBar = {
            TopAppBar(
                // Beside the button that saves, a large title would be cut in the middle of a word.
                { Text(title, Modifier.semantics { heading() }, style = if (largeText) MaterialTheme.typography.titleMedium else LocalTextStyle.current) },
                navigationIcon = { ActionIcon(R.drawable.ic_close, text(R.string.m_form_close), close) },
                actions = {
                    if (busy) CircularProgressIndicator(Modifier.padding(horizontal = 24.dp).size(24.dp), strokeWidth = 2.dp)
                    else TextButton(onDone, enabled = enabled) { Text(done, style = MaterialTheme.typography.titleSmall) }
                },
                colors = TopAppBarDefaults.topAppBarColors(containerColor = MaterialTheme.colorScheme.background),
            )
        },
        // Above the keyboard, open most of the time here: a refusal must be seen.
        snackbarHost = { SnackbarHost(LocalSnackbar.current, Modifier.windowInsetsPadding(WindowInsets.ime.exclude(WindowInsets.navigationBars))) },
        containerColor = MaterialTheme.colorScheme.background,
    ) { insets ->
        Box(Modifier.fillMaxSize().padding(insets).imePadding().verticalScroll(rememberScrollState()), Alignment.TopCenter) {
            Column(Modifier.widthIn(max = 560.dp).padding(16.dp), Arrangement.spacedBy(16.dp), content = content)
        }
    }
    if (leaving) Confirm(text(R.string.m_form_discard), text(R.string.m_form_discardBody), text(R.string.m_form_discardGo), { leaving = false }) { navigator.back() }
}

/** A choice, from the bottom of the screen. [title] is in its heading. */
@Composable
fun ChoiceSheet(title: String, onClose: () -> Unit, content: @Composable ColumnScope.() -> Unit) {
    BottomSheet(onClose) {
        Column(Modifier.fillMaxWidth().weight(1f, fill = false).verticalScroll(rememberScrollState()).padding(horizontal = 16.dp).navigationBarsPadding().padding(bottom = 16.dp), Arrangement.spacedBy(16.dp)) {
            Text(title, Modifier.fillMaxWidth().semantics { heading() }, style = MaterialTheme.typography.titleLarge, textAlign = TextAlign.Center)
            content()
        }
    }
}

@Composable
fun BottomSheet(onClose: () -> Unit, content: @Composable ColumnScope.() -> Unit) {
    ModalBottomSheet(onClose, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true), containerColor = MaterialTheme.colorScheme.background) {
        content()
        // The page's own messages are under the sheet.
        SnackbarHost(LocalSnackbar.current)
    }
}

/** Asks before something that cannot be taken back; [action] says what it does, once [enabled]. */
@Composable
fun Confirm(title: String, body: String?, action: String, onDismiss: () -> Unit, enabled: Boolean = true, onConfirm: () -> Unit) {
    AlertDialog(
        onDismiss, title = { Text(title) }, text = body?.let { { Text(it) } },
        confirmButton = { TextButton({ onDismiss(); onConfirm() }, enabled = enabled) { Text(action, color = if (enabled) MaterialTheme.colorScheme.error else Color.Unspecified) } },
        dismissButton = { TextButton(onDismiss) { Text(text(R.string.common_cancel)) } },
    )
}

/** One line of text to type. The dialog stays with what was typed until [save] is done, and says why it could not be; [done] is said then. */
@Composable
fun TextDialog(title: String, initial: String, onDismiss: () -> Unit, @StringRes done: Int?, hint: String? = null, words: Boolean = true, lines: Int = 1, empty: Boolean = true, save: suspend (Api, String) -> Unit) {
    val act = rememberAct()
    var value by rememberSaveable(stateSaver = TextFieldValue.Saver) { mutableStateOf(TextFieldValue(initial, TextRange(initial.length))) }
    var problem by rememberSaveable { mutableStateOf<Int?>(null) }
    var attempt by rememberSaveable { mutableStateOf<String?>(null) }
    val outcome = act.outcome
    LaunchedEffect(outcome) {
        if (outcome == null || outcome.attempt != attempt) return@LaunchedEffect
        act.outcome = null
        problem = outcome.problem
        if (outcome.problem == null) onDismiss()
    }
    // Closed while it is sent, it could not say that it was refused.
    val close = { if (!act.busy) onDismiss() }
    val send = {
        val id = UUID.randomUUID().toString()
        attempt = id
        act(done, then = { act.outcome = Act.Outcome(id, null) }, onProblem = { act.outcome = Act.Outcome(id, it) }) { save(it, value.text.trim()) }
    }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    AlertDialog(
        close, title = { Text(title) },
        text = {
            OutlinedTextField(
                value, { value = it; problem = null }, Modifier.fillMaxWidth().focusRequester(focus), isError = problem != null, singleLine = lines == 1, minLines = lines,
                supportingText = (problem?.let { text(it) } ?: hint)?.let { { Text(it, Modifier.semantics { liveRegion = LiveRegionMode.Polite }) } }, shape = RoundedCornerShape(16.dp),
                keyboardOptions = KeyboardOptions(if (words) KeyboardCapitalization.Sentences else KeyboardCapitalization.None),
            )
        },
        confirmButton = { TextButton(send, enabled = !act.busy && (empty || value.text.isNotBlank())) { Text(text(R.string.common_save)) } },
        dismissButton = { TextButton(close, enabled = !act.busy) { Text(text(R.string.common_cancel)) } },
    )
}

@Composable
fun DateDialog(initial: LocalDate, onDismiss: () -> Unit, onPick: (LocalDate) -> Unit) {
    val state = rememberDatePickerState(initial.atStartOfDay(ZoneOffset.UTC).toInstant().toEpochMilli())
    DatePickerDialog(
        onDismiss,
        confirmButton = { TextButton({ onDismiss(); state.selectedDateMillis?.let { onPick(Instant.ofEpochMilli(it).atZone(ZoneOffset.UTC).toLocalDate()) } }) { Text(text(R.string.m_ok)) } },
        dismissButton = { TextButton(onDismiss) { Text(text(R.string.common_cancel)) } },
    ) { DatePicker(state) }
}

@Composable
fun SwitchRow(title: String, checked: Boolean, enabled: Boolean = true, subtitle: String? = null, leading: (@Composable () -> Unit)? = null, onChange: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth().toggleable(checked, enabled, Role.Switch, onValueChange = onChange).heightIn(min = 56.dp).padding(horizontal = 16.dp, vertical = 8.dp),
        Arrangement.spacedBy(16.dp), Alignment.CenterVertically,
    ) {
        leading?.invoke()
        Column(Modifier.weight(1f)) {
            Text(title, style = rowTitle)
            if (subtitle != null) Text(subtitle, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Switch(checked, null, enabled = enabled)
    }
}

/** A row that opens a choice, with what is chosen. */
@Composable
fun PickRow(title: String, value: String, leading: (@Composable () -> Unit)? = null, onClick: () -> Unit) =
    ListRow(title, leading = leading, chevron = true, label = true, onClick = onClick, trailing = if (value.isEmpty()) null else ({ Value(value) }))

/** The big amount of a form, always positive: what it is for says its sign. */
@Composable
fun AmountField(value: String, onChange: (String) -> Unit, currency: String, label: String, focused: Boolean = false) {
    val locale = locale()
    val separator = decimalSeparator(locale)
    val focus = remember { FocusRequester() }
    if (focused) LaunchedEffect(Unit) { focus.requestFocus() }
    // Where this language puts the currency's sign: before or after the figures.
    val zero = Money(0, currency).format(locale)
    val before = zero.takeWhile { !it.isDigit() }
    val after = zero.takeLastWhile { !it.isDigit() }
    val style = MaterialTheme.typography.displayMedium.copy(fontWeight = FontWeight.Bold, color = MaterialTheme.colorScheme.onBackground)
    var field by remember { mutableStateOf(TextFieldValue(value, TextRange(value.length))) }
    if (field.text != value) field = TextFieldValue(value, TextRange(value.length))
    BasicTextField(
        field,
        { typed ->
            val text = typed.text.map { if (it == '.' || it == ',') separator else it }.joinToString("").filter { it.isDigit() || it == separator }
            if (text.count { it == separator } <= 1 && text.length <= 14) {
                field = typed.copy(text = text)
                if (text != value) onChange(text)
            }
        },
        Modifier.fillMaxWidth().focusRequester(focus).semantics { contentDescription = label },
        textStyle = style.copy(textAlign = TextAlign.Center), singleLine = true, cursorBrush = SolidColor(MaterialTheme.colorScheme.primary),
        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Decimal),
        visualTransformation = CurrencySign(before, after, MaterialTheme.colorScheme.outline),
    )
}

/** Shows the currency's sign around the figures, and a faint zero while there are none. */
private class CurrencySign(private val before: String, private val after: String, private val faint: Color) : VisualTransformation {
    override fun filter(text: AnnotatedString): TransformedText {
        val length = text.length
        val shown = if (length > 0) AnnotatedString(before + text.text + after) else AnnotatedString(before + "0" + after, SpanStyle(faint))
        return TransformedText(shown, object : OffsetMapping {
            override fun originalToTransformed(offset: Int) = before.length + offset
            override fun transformedToOriginal(offset: Int) = (offset - before.length).coerceIn(0, length)
        })
    }

    override fun equals(other: Any?) = other is CurrencySign && other.before == before && other.after == after && other.faint == faint
    override fun hashCode() = before.hashCode() * 31 + after.hashCode()
}
