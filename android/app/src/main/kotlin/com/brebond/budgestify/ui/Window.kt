package com.brebond.budgestify.ui

import androidx.compose.material3.adaptive.currentWindowAdaptiveInfoV2
import androidx.compose.runtime.Composable
import androidx.window.core.layout.WindowSizeClass

/** The room there is, never the device: a tablet's window can be as narrow as a phone. */
@Composable
fun windowSize(): WindowSizeClass = currentWindowAdaptiveInfoV2().windowSizeClass
