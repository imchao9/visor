package com.visor.app.ui.components

import android.os.SystemClock
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusManager
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.Velocity
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.ui.theme.VisorColors
import kotlin.math.abs

/**
 * Pure, deterministic state machine guarding conversation ModalBottomSheets against accidental
 * pull-to-dismiss while scrolling messages.
 *
 * Guarantees:
 * 1. Scrolling or flinging inside the conversation list NEVER collapses the sheet.
 * 2. Downward overscroll past the top only initiates dismissal if the gesture STARTED while
 *    already resting at scrollTop == 0 (past the 180ms scroll cooldown) AND exceeds the
 *    deliberate threshold (default 72dp).
 * 3. Partial drags below threshold return false from confirmValueChange so Material 3 cleanly
 *    rebounds the sheet back to Expanded.
 * 4. Explicit Close button, scrim tap (outside cooldown), and System Back still dismiss cleanly.
 */
@Stable
class SheetDismissGuardState(
    val dismissThresholdPx: Float,
    val scrollCooldownMs: Long = 180L,
    val dragSlopPx: Float = 12f,
    val settleGraceMs: Long = 140L
) {
    var explicitDismissRequested: Boolean = false
        private set

    var isPointerInsideSheet: Boolean = false
        private set

    var dragStartedOnHandle: Boolean = false
        private set

    var didScrollInCurrentGesture: Boolean = false
        private set

    var startedAtTop: Boolean = true
        private set

    var pullDownAccumPx: Float by mutableFloatStateOf(0f)
        private set

    var dragDownDistancePx: Float by mutableFloatStateOf(0f)
        private set

    var isPullHintVisible: Boolean by mutableStateOf(false)
        private set

    var isPullReadyToDismiss: Boolean by mutableStateOf(false)
        private set

    private var lastScrollActivityMs: Long = -10_000L
    private var lastSheetTouchUpMs: Long = -10_000L
    private var hadVerticalDragInLastTouch: Boolean = false
    private var lastTouchAllowedDismiss: Boolean = false
    private var touchStartY: Float = 0f
    private var touchStartX: Float = 0f

    fun requestExplicitDismiss() {
        explicitDismissRequested = true
    }

    fun isWithinScrollCooldown(nowMs: Long): Boolean {
        return (nowMs - lastScrollActivityMs) in 0L until scrollCooldownMs
    }

    fun onTouchDown(x: Float, y: Float, onHandle: Boolean, isAtTop: Boolean, nowMs: Long) {
        isPointerInsideSheet = true
        dragStartedOnHandle = onHandle
        startedAtTop = isAtTop
        didScrollInCurrentGesture = false
        hadVerticalDragInLastTouch = false
        lastTouchAllowedDismiss = false
        pullDownAccumPx = 0f
        dragDownDistancePx = 0f
        touchStartX = x
        touchStartY = y
        isPullHintVisible = false
        isPullReadyToDismiss = false
        if (!onHandle && isWithinScrollCooldown(nowMs)) {
            startedAtTop = false
        }
    }

    fun onTouchMove(x: Float, y: Float, isAtTop: Boolean, nowMs: Long) {
        if (!isPointerInsideSheet) return
        val dx = x - touchStartX
        val dy = y - touchStartY
        if (abs(dy) > dragSlopPx && abs(dy) > abs(dx)) {
            hadVerticalDragInLastTouch = true
        }
        if (dy <= 0f) {
            // Upward drag means scrolling down through newer messages; lock out pull-to-dismiss
            if (dy < -dragSlopPx && !dragStartedOnHandle) {
                didScrollInCurrentGesture = true
                lastScrollActivityMs = nowMs
            }
            dragDownDistancePx = 0f
            pullDownAccumPx = 0f
            isPullHintVisible = false
            isPullReadyToDismiss = false
            return
        }
        if (dragStartedOnHandle) {
            dragDownDistancePx = dy
            isPullHintVisible = dy > dragSlopPx
            isPullReadyToDismiss = dy >= dismissThresholdPx
        } else if (startedAtTop && isAtTop && !didScrollInCurrentGesture && !isWithinScrollCooldown(nowMs)) {
            dragDownDistancePx = dy
            isPullHintVisible = pullDownAccumPx > dragSlopPx
            isPullReadyToDismiss = pullDownAccumPx >= dismissThresholdPx
        } else {
            dragDownDistancePx = 0f
            isPullHintVisible = false
            isPullReadyToDismiss = false
        }
    }

    fun onTouchUpOrCancel(isAtTop: Boolean, nowMs: Long) {
        if (!isPointerInsideSheet) return
        lastTouchAllowedDismiss = computeCurrentDragAllowsDismiss(isAtTop, nowMs)
        isPointerInsideSheet = false
        lastSheetTouchUpMs = nowMs
        isPullHintVisible = false
        isPullReadyToDismiss = false
    }

    fun onContentScrolled(consumedY: Float, nowMs: Long) {
        if (abs(consumedY) > 0.5f) {
            didScrollInCurrentGesture = true
            lastScrollActivityMs = nowMs
            pullDownAccumPx = 0f
            dragDownDistancePx = 0f
            isPullHintVisible = false
            isPullReadyToDismiss = false
        }
    }

    /**
     * Called from NestedScrollConnection.onPostScroll when child scrollable list has unconsumed
     * downward delta (availableY > 0). Returns the Y amount that MUST be consumed by the guard
     * so it does NOT leak to ModalBottomSheet's dismiss draggable.
     */
    fun consumeDownwardOverscroll(
        availableY: Float,
        isAtTop: Boolean,
        isUserInput: Boolean,
        nowMs: Long
    ): Float {
        if (availableY <= 0f) return 0f
        // Never allow fling / momentum inertia to leak into sheet dismissal
        if (!isUserInput) {
            lastScrollActivityMs = nowMs
            return availableY
        }
        // Never allow dismissal if list scrolled during this gesture, isn't at top, or is in cooldown
        if (!isAtTop || !startedAtTop || didScrollInCurrentGesture || isWithinScrollCooldown(nowMs)) {
            lastScrollActivityMs = nowMs
            pullDownAccumPx = 0f
            isPullHintVisible = false
            isPullReadyToDismiss = false
            return availableY
        }

        val prev = pullDownAccumPx
        val next = prev + availableY
        pullDownAccumPx = next
        isPullHintVisible = next > dragSlopPx
        isPullReadyToDismiss = next >= dismissThresholdPx

        // Absorb everything until deliberate pull-down threshold is crossed
        if (next < dismissThresholdPx) {
            return availableY
        }
        val toAbsorb = (dismissThresholdPx - prev).coerceAtLeast(0f)
        return toAbsorb
    }

    fun onPreFling(nowMs: Long) {
        if (didScrollInCurrentGesture) {
            lastScrollActivityMs = nowMs
        }
    }

    /**
     * Always consumes residual downward fling velocity from inner scrollables so inertia reaching
     * the top of a conversation can NEVER fling the sheet closed.
     */
    fun consumePostFlingDownward(availableY: Float, nowMs: Long): Float {
        if (didScrollInCurrentGesture || abs(availableY) > 1f) {
            lastScrollActivityMs = nowMs
        }
        val hadScroll = didScrollInCurrentGesture
        didScrollInCurrentGesture = false
        if (!isPointerInsideSheet) {
            pullDownAccumPx = 0f
            isPullHintVisible = false
            isPullReadyToDismiss = false
        }
        return if (availableY > 0f && (!dragStartedOnHandle || hadScroll)) availableY else 0f
    }

    private fun computeCurrentDragAllowsDismiss(isAtTop: Boolean, nowMs: Long): Boolean {
        if (explicitDismissRequested) return true
        if (dragStartedOnHandle) {
            return dragDownDistancePx >= dismissThresholdPx
        }
        if (didScrollInCurrentGesture || !startedAtTop || !isAtTop || isWithinScrollCooldown(nowMs)) {
            return false
        }
        return pullDownAccumPx >= dismissThresholdPx
    }

    fun shouldAllowHide(isAtTop: Boolean, nowMs: Long): Boolean {
        if (explicitDismissRequested) return true
        if (isPointerInsideSheet) {
            return computeCurrentDragAllowsDismiss(isAtTop, nowMs)
        }
        // If settling immediately after an in-sheet vertical drag, honor that drag's gate result
        val recentSheetDrag = hadVerticalDragInLastTouch && (nowMs - lastSheetTouchUpMs) in 0L..settleGraceMs
        if (recentSheetDrag) {
            return lastTouchAllowedDismiss
        }
        // Block accidental scrim/edge dismissals during active scroll cooldown
        if (isWithinScrollCooldown(nowMs)) {
            return false
        }
        // Clean scrim tap or system back press
        return true
    }

    @OptIn(ExperimentalMaterial3Api::class)
    fun confirmSheetValueChange(target: SheetValue, isAtTop: Boolean, nowMs: Long = SystemClock.uptimeMillis()): Boolean {
        if (target != SheetValue.Hidden) return true
        return shouldAllowHide(isAtTop = isAtTop, nowMs = nowMs)
    }
}

@Composable
fun rememberSheetDismissGuard(
    dismissThreshold: Dp = 72.dp,
    scrollCooldownMs: Long = 180L
): SheetDismissGuardState {
    val thresholdPx = with(LocalDensity.current) { dismissThreshold.toPx() }
    val slopPx = with(LocalDensity.current) { 10.dp.toPx() }
    return remember(thresholdPx, scrollCooldownMs) {
        SheetDismissGuardState(
            dismissThresholdPx = thresholdPx,
            scrollCooldownMs = scrollCooldownMs,
            dragSlopPx = slopPx
        )
    }
}

/**
 * NestedScrollConnection attached to scrollable message lists inside a ModalBottomSheet.
 * Prevents scroll/fling from accidentally closing the sheet and optionally clears keyboard focus
 * on user scroll without competing with tap/selection gestures.
 */
fun createSheetContentNestedScrollConnection(
    guard: SheetDismissGuardState,
    isAtTop: () -> Boolean,
    focusManager: FocusManager? = null,
    nowMsProvider: () -> Long = { SystemClock.uptimeMillis() }
): NestedScrollConnection = object : NestedScrollConnection {
    override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
        if (source == NestedScrollSource.UserInput && abs(available.y) > 1.5f) {
            focusManager?.clearFocus()
        }
        return Offset.Zero
    }

    override fun onPostScroll(
        consumed: Offset,
        available: Offset,
        source: NestedScrollSource
    ): Offset {
        val now = nowMsProvider()
        if (abs(consumed.y) > 0.5f) {
            guard.onContentScrolled(consumed.y, now)
        }
        if (available.y > 0f) {
            val absorb = guard.consumeDownwardOverscroll(
                availableY = available.y,
                isAtTop = isAtTop(),
                isUserInput = source == NestedScrollSource.UserInput,
                nowMs = now
            )
            if (absorb > 0f) {
                return Offset(0f, absorb)
            }
        }
        return Offset.Zero
    }

    override suspend fun onPreFling(available: Velocity): Velocity {
        guard.onPreFling(nowMsProvider())
        return Velocity.Zero
    }

    override suspend fun onPostFling(consumed: Velocity, available: Velocity): Velocity {
        val absorb = guard.consumePostFlingDownward(available.y, nowMsProvider())
        return if (absorb > 0f) Velocity(0f, absorb) else Velocity.Zero
    }
}

/**
 * Non-consuming pointer observer attached to the sheet content body or handle to feed touch
 * lifecycle events into [SheetDismissGuardState] using window-space coordinates (invariant to
 * the bottom sheet translating downward under the finger) without interfering with scrolls/taps.
 */
@Composable
fun Modifier.observeSheetTouch(
    guard: SheetDismissGuardState,
    onHandle: Boolean,
    isAtTop: () -> Boolean,
    nowMsProvider: () -> Long = { SystemClock.uptimeMillis() }
): Modifier {
    val coordsHolder = remember { arrayOfNulls<LayoutCoordinates>(1) }
    return this
        .onGloballyPositioned { coordsHolder[0] = it }
        .pointerInput(guard, onHandle) {
            awaitPointerEventScope {
                while (true) {
                    val event = awaitPointerEvent(PointerEventPass.Initial)
                    val changes = event.changes
                    val anyDown = changes.any { it.pressed }
                    val primary = changes.firstOrNull()
                    val now = nowMsProvider()
                    if (primary != null) {
                        val coords = coordsHolder[0]
                        val winPos = if (coords != null && coords.isAttached) {
                            coords.localToWindow(primary.position)
                        } else {
                            primary.position
                        }
                        if (anyDown && !guard.isPointerInsideSheet) {
                            guard.onTouchDown(
                                x = winPos.x,
                                y = winPos.y,
                                onHandle = onHandle,
                                isAtTop = isAtTop(),
                                nowMs = now
                            )
                        } else if (anyDown) {
                            guard.onTouchMove(
                                x = winPos.x,
                                y = winPos.y,
                                isAtTop = isAtTop(),
                                nowMs = now
                            )
                        } else if (guard.isPointerInsideSheet) {
                            guard.onTouchUpOrCancel(isAtTop = isAtTop(), nowMs = now)
                        }
                    }
                }
            }
        }
}

/**
 * Lightweight NestedScrollConnection that dismisses the soft keyboard only when the user actually
 * drags a scrollable list (avoids detectTapGestures / clickable contention on LazyColumn).
 */
@Composable
fun rememberDismissKeyboardOnScroll(focusManager: FocusManager): NestedScrollConnection {
    return remember(focusManager) {
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                if (source == NestedScrollSource.UserInput && abs(available.y) > 1.5f) {
                    focusManager.clearFocus()
                }
                return Offset.Zero
            }
        }
    }
}

/**
 * Guarded drag handle for conversation ModalBottomSheets:
 * - Only dragging from this handle (or pulling >= 72dp from rest at scrollTop == 0) dismisses.
 * - Shows a calm pull progress cue ("继续下拉收起" -> "松开收起对话") during intentional drag.
 */
@Composable
fun GuardedSheetDragHandle(
    guard: SheetDismissGuardState,
    isAtTop: () -> Boolean = { true }
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .observeSheetTouch(guard = guard, onHandle = true, isAtTop = isAtTop)
            .padding(top = 10.dp, bottom = 6.dp),
        horizontalArrangement = Arrangement.Center,
        verticalAlignment = Alignment.CenterVertically
    ) {
        if (guard.isPullHintVisible) {
            Text(
                text = if (guard.isPullReadyToDismiss) "松开收起对话" else "继续下拉收起",
                fontSize = 11.sp,
                fontWeight = FontWeight.SemiBold,
                color = if (guard.isPullReadyToDismiss) VisorColors.Primary else VisorColors.TextMuted,
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(if (guard.isPullReadyToDismiss) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                    .padding(horizontal = 10.dp, vertical = 2.dp)
            )
        } else {
            Box(
                modifier = Modifier
                    .width(36.dp)
                    .height(4.dp)
                    .clip(RoundedCornerShape(999.dp))
                    .background(VisorColors.TextMuted.copy(alpha = 0.36f))
            )
        }
    }
}
