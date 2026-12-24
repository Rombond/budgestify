@file:OptIn(ExperimentalMaterial3Api::class)

package com.brebond.budgestify.ui.transactions

import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.runtime.Composable
import androidx.compose.runtime.saveable.Saver
import kotlinx.serialization.json.Json

val FiltersSaver = Saver<Filters, String>({ Json.encodeToString(it) }, { Json.decodeFromString<Filters>(it) })

@Composable
fun FilterSheet(filters: Filters, onClose: () -> Unit, onApply: (Filters) -> Unit) {}

@Composable
fun WaitingEntries() {}
