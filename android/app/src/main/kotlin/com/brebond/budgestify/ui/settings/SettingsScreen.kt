package com.brebond.budgestify.ui.settings

import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.material3.TextButton
import com.brebond.budgestify.R
import com.brebond.budgestify.app.graph
import com.brebond.budgestify.ui.components.Page
import com.brebond.budgestify.ui.components.block
import com.brebond.budgestify.ui.text
import kotlinx.coroutines.launch

@Composable
fun SettingsScreen() {
    val graph = graph()
    Page(text(R.string.nav_group_settings)) {
        block { TextButton({ graph.scope.launch { graph.sessions.logout() } }) { Text(text(R.string.shell_logout)) } }
    }
}
