package com.brebond.budgestify

import android.app.Application
import com.brebond.budgestify.app.AppGraph

class BudgestifyApp : Application() {
    val graph by lazy { AppGraph(this) }
}
