package com.visor.app.v2.ui

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

internal class ZoomPillState(private val scope: CoroutineScope, initialScale: Float) {
    private var scale = initialScale
    private var timeout: Job? = null
    var visible by mutableStateOf(false)
        private set

    fun onZoomChanged(newScale: Float) {
        if (newScale == scale) return
        scale = newScale
        if (scale > 1.12f) show() else dismiss()
    }

    fun onModeToggle() {
        if (scale > 1.12f) show()
    }

    private fun show() {
        timeout?.cancel()
        visible = true
        timeout = scope.launch {
            delay(2500L)
            visible = false
        }
    }

    fun dismiss() {
        timeout?.cancel()
        timeout = null
        visible = false
    }
}
