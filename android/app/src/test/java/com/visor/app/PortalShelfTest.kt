package com.visor.app

import com.visor.app.data.ClipboardItemDto
import com.visor.app.data.ClipboardSyncHelper
import com.visor.app.data.TransferItemDto
import java.io.File
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.yield
import org.junit.Assert.*
import org.junit.Rule
import org.junit.rules.TemporaryFolder
import org.junit.Test

class PortalShelfTest {
    @get:Rule val temporary = TemporaryFolder()

    private val clip = ClipboardItemDto(id = "a", text = "来自 Mac", sourceDevice = "mac",
        sourceNodeId = "target", createdAt = 1_800_000_000L, sha256 = "hash")
    private val file = TransferItemDto(id = "a", filename = "报告.pdf", direction = "mac_to_phone",
        sourceDevice = "mac", nodeId = "target", createdAt = 1_799_999_999_999L)
    private fun text(id: String) = ShelfItem.from(clip.copy(id = id), "target")!!

    @Test fun touchingPausesRatherThanRestartsToastDeadline() {
        val timer = PortalTimer()
        assertEquals(2500L, timer.resume(0L))
        timer.pause(800L)
        timer.pause(2400L)
        assertEquals(1700L, timer.resume(8000L))
        timer.pause(9900L)
        assertEquals(0L, timer.resume(11000L))
    }

    @Test fun transientFocusAvoidsImeTargetAndDefaultIsNotFocusable() {
        val ime = android.view.WindowManager.LayoutParams.FLAG_ALT_FOCUSABLE_IM
        val idle = android.view.WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE
        assertEquals(ime, portalOverlayFlags(true) and (idle or ime))
        assertEquals(idle, portalOverlayFlags(false) and (idle or ime))
        assertTrue(PORTAL_FOCUS_MS in 1L..180L)
    }

    @Test fun transferAndClipboardEchoesUseComparableClocks() {
        val inbox = PortalInbox()
        inbox.phoneWrite("hash", clip.createdAt * 1000L + 980)
        assertNull(inbox.accept(ShelfItem.from(clip.copy(autoSync = true), "")!!, true))
        assertEquals(1L, inbox.accept(ShelfItem.from(clip.copy(id = "new", sha256 = "different", autoSync = true), "")!!, true))
    }

    @Test fun tapAndInwardSwipeOnlyOpenShelf() {
        assertTrue(opensShelf(0f, 0f, false))
        assertTrue(opensShelf(-24f, 3f, false))
        assertFalse(opensShelf(30f, 3f, false))
        assertFalse(opensShelf(-24f, 46f, false))
        assertFalse(opensShelf(-30f, 0f, true))
        assertFalse(opensShelf(0f, 0f, true))
    }

    @Test fun foregroundLandscapeDragAndShelfTakePrecedence() {
        assertEquals(PortalMode.TOAST, portalMode(false, false, false, false, true))
        assertEquals(PortalMode.HIDDEN, portalMode(true, false, false, false, true))
        assertEquals(PortalMode.HIDDEN, portalMode(false, true, false, false, true))
        assertEquals(PortalMode.DROP, portalMode(false, false, true, false, true))
        assertEquals(PortalMode.SHELF, portalMode(false, false, false, true, true))
        assertTrue(canShowIncoming(false, true, PortalMode.BAR, false))
        for (mode in PortalMode.entries) {
            if (mode != PortalMode.BAR) assertFalse(canShowIncoming(false, true, mode, false))
        }
        assertFalse(canShowIncoming(true, true, PortalMode.BAR, false))
        assertFalse(canShowIncoming(false, false, PortalMode.BAR, false))
        assertFalse(canShowIncoming(false, true, PortalMode.BAR, true))
    }

    @Test fun catchUpAndNonAdjacentReplaysCannotGenerateAnArrival() {
        val inbox = PortalInbox()
        assertNull(inbox.accept(text("old"), false))
        assertNull(inbox.accept(text("old"), true))
        assertEquals(1L, inbox.accept(text("z"), true))
        assertEquals(2L, inbox.accept(text("a"), true))
        assertNull(inbox.accept(text("z"), true))
        assertNull(inbox.accept(text("a"), false))
        assertEquals(3L, inbox.accept(ShelfItem.from(file, "target")!!, true))
        assertNull(inbox.accept(ShelfItem.from(file.copy(cloudReady = true), "target")!!, true))
    }

    @Test fun excludesOtherNodesInvalidPayloadsAndPhoneTraffic() {
        assertNull(ShelfItem.from(clip, "other"))
        assertNull(ShelfItem.from(file, "other"))
        assertNull(ShelfItem.from(clip.copy(sourceDevice = "android"), ""))
        assertNull(ShelfItem.from(clip.copy(sourceDevice = ""), ""))
        assertNull(ShelfItem.from(clip.copy(id = ""), "target"))
        assertNull(ShelfItem.from(clip.copy(text = " "), "target"))
        assertNull(ShelfItem.from(clip.copy(kind = "image", mimeType = "text/html"), "target"))
        assertNull(ShelfItem.from(file.copy(direction = "phone_to_mac"), ""))
        assertNull(ShelfItem.from(file.copy(sourceDevice = "android"), ""))
        assertNull(ShelfItem.from(file.copy(id = ""), ""))
    }

    @Test fun phoneHashEchoIsSuppressedButExplicitRepeatIsNew() {
        val inbox = PortalInbox()
        inbox.phoneWrite("hash", clip.createdAt - 1)
        val echo = ShelfItem.from(clip.copy(autoSync = true), "")!!
        assertNull(inbox.accept(echo, true))
        assertEquals(1L, inbox.accept(text("intentional"), true))
        val later = clip.copy(autoSync = true, createdAt = clip.createdAt + 31, id = "later")
        assertEquals(2L, inbox.accept(ShelfItem.from(later, "")!!, true))
    }

    @Test fun summaryIsSingleLineAndDoesNotSplitSurrogatePairs() {
        assertEquals("你好 世界", portalSummary("  你好\n\t 世界  "))
        assertEquals("", portalSummary("  "))
        val value = "字".repeat(119) + "📋"
        assertEquals(value, portalSummary(value))
        assertEquals(value + "…", portalSummary(value + "extra"))
    }

    @Test fun linkCopiesFullTextUnlessOpenIsExplicitlyRequested() {
        val original = "原文\n https://example.org/a(b)。尾注"
        val item = ShelfItem.from(clip.copy(text = original), "")!!
        assertEquals(original, item.text)
        assertNull(item.openTarget(false))
        assertEquals("https://example.org/a(b)", item.openTarget(true))
        assertNull(text("plain").openTarget(true))
        assertNull(ShelfItem.from(clip.copy(text = "javascript:void(0)"), "")!!.openTarget(true))
        assertNull(ShelfItem.from(file.copy(filename = "https://example.org"), "")!!.openTarget(true))
    }

    @Test fun sixMostRecentUseComparableTimesAndNamespacedIds() {
        val list = (0..8).map { ShelfItem.from(clip.copy(id = "c$it", createdAt = clip.createdAt - it), "")!! }
        val newestFile = ShelfItem.from(file, "")!!
        val result = recentShelf(list.reversed() + newestFile + list.first())
        assertEquals(listOf("clip:c0", "file:a", "clip:c1", "clip:c2", "clip:c3", "clip:c4"), result.map { it.key })
        assertEquals(2, recentShelf(listOf(text("a"), newestFile)).size)
        assertTrue(recentShelf(emptyList()).isEmpty())
    }

    @Test fun onlyImagesQualifyAndPanoramasAreBounded() {
        assertTrue(ShelfItem.from(clip.copy(kind = "image", text = "", mimeType = "image/jpeg"), "")!!.image)
        assertTrue(ShelfItem.from(file.copy(mimeType = "image/png"), "")!!.image)
        assertFalse(ShelfItem.from(file.copy(filename = "looks-like.jpg"), "")!!.image)
        assertFalse(ShelfItem.from(clip.copy(mimeType = "image/png"), "")!!.image)
        assertEquals(1, portalSampleSize(40, 32, 80))
        assertEquals(32, portalSampleSize(4000, 3000, 80))
        assertTrue(60000 / portalSampleSize(20, 60000, 100) <= 400)
        assertEquals(1, portalSampleSize(-1, 8, 16))
    }

    @Test fun focusRestoresBeforeTheFirstAttachmentAndAfterTeardown() {
        assertTrue(shouldRestorePortalFocus(focusApplied = true, attached = false))
        assertTrue(shouldRestorePortalFocus(focusApplied = true, attached = true))
        assertTrue(shouldRestorePortalFocus(focusApplied = false, attached = true))
        assertFalse(shouldRestorePortalFocus(focusApplied = false, attached = false))
    }

    @Test fun outboundDragDefersRebuildAndReorderingUntilOneReset() {
        val drag = PortalDragGuard()
        assertFalse(drag.defer(PortalMode.SHELF))
        drag.begin()
        for (mode in listOf(PortalMode.TOAST, PortalMode.SHELF, PortalMode.BAR, PortalMode.DROP)) {
            assertTrue(drag.defer(mode))
        }
        assertTrue(drag.active)
        assertTrue(drag.finish())
        assertFalse(drag.active)
        assertFalse(drag.finish())
        assertFalse(drag.defer(PortalMode.BAR))
    }

    @Test fun hiddenCanInterruptDragAndANewDragHasNoPendingWork() {
        val drag = PortalDragGuard()
        drag.begin()
        assertTrue(drag.defer(PortalMode.SHELF))
        assertFalse(drag.defer(PortalMode.HIDDEN))
        drag.finish()
        drag.begin()
        assertFalse(drag.finish())
        assertFalse(drag.active)
    }

    @Test fun httpPushSuppressesAutoEchoAfterSocketGapButNotManualCopies() {
        val hash = "http-push-without-ws"
        ClipboardSyncHelper.markPushed(hash)
        ClipboardSyncHelper.markPushed("another-http-push")
        val inbox = PortalInbox()
        val echo = clip.copy(sha256 = hash, autoSync = true)
        assertNull(inbox.accept(ShelfItem.from(echo, "target")!!, true))
        val manual = echo.copy(id = "manual", autoSync = false)
        assertEquals(1L, inbox.accept(ShelfItem.from(manual, "target")!!, true))
        assertFalse(ClipboardSyncHelper.wasRecentlyPushed(hash, System.currentTimeMillis() + 31_000L))
    }

    @Test fun cancelledLoadIsNeverReportedAsAnOrdinaryFailure() = runTest {
        val cancelled = CancellationException("superseded")
        val caught = runCatching { portalLoadOrNull<String> { throw cancelled } }.exceptionOrNull()
        assertSame(cancelled, caught)
        assertNull(portalLoadOrNull<String> { throw IOException("offline") })
    }

    @Test fun cancelledChildCannotPublishEvenIfProviderReturnsNormally() = runTest {
        var published = false
        val child = launch {
            portalLoadOrNull {
                currentCoroutineContext().cancel()
                "late preview"
            }
            published = true
        }
        child.join()
        assertTrue(child.isCancelled)
        assertFalse(published)
    }

    @Test fun failedPrefetchCanRetryAndConcurrentReadersShareSuccess() = runTest {
        val local = temporary.newFile()
        var attempts = 0
        val file = PortalFile {
            if (++attempts == 1) throw IOException("temporary")
            yield()
            local
        }
        assertNull(file.get())
        val copy = async { file.get() }
        val save = async { file.get() }
        assertSame(local, copy.await())
        assertSame(local, save.await())
        assertSame(local, file.get())
        assertEquals(2, attempts)
    }

    @Test fun imageCacheReplacesEmptyEntryThenReusesTheCompleteFile() = runTest {
        val dir = temporary.newFolder()
        val bytes = "image fixture".toByteArray()
        val hash = ClipboardSyncHelper.sha256Hex(bytes)
        val item = clip.copy(kind = "image", mimeType = "image/jpeg", sha256 = hash)
        val expected = File(dir, "mac-$hash.jpg")
        assertTrue(expected.createNewFile())
        assertEquals(expected, preparePortalImage(dir, item) { bytes })
        assertArrayEquals(bytes, expected.readBytes())
        assertEquals(expected, preparePortalImage(dir, item) { error("unexpected download") })
        assertEquals(listOf(expected), dir.listFiles()!!.toList())
    }

    @Test fun imageCacheRejectsMismatchesAndNeverUsesUntrustedPathComponents() = runTest {
        val dir = temporary.newFolder()
        val bytes = byteArrayOf(7, 9)
        val item = clip.copy(kind = "image", mimeType = "image/png", sha256 = "0".repeat(64))
        assertTrue(runCatching { preparePortalImage(dir, item) { bytes } }.isFailure)
        assertTrue(dir.listFiles()!!.isEmpty())
        val safe = preparePortalImage(dir, item.copy(sha256 = "../../untrusted")) { bytes }
        assertEquals(File(dir, "mac-${ClipboardSyncHelper.sha256Hex(bytes)}.png"), safe)
    }

    @Test fun failedAtomicRenameLeavesNoPartFile() = runTest {
        val dir = temporary.newFolder()
        val bytes = byteArrayOf(1, 2, 3)
        val hash = ClipboardSyncHelper.sha256Hex(bytes)
        val blocked = File(dir, "mac-$hash.png")
        assertTrue(blocked.mkdir())
        val item = clip.copy(kind = "image", mimeType = "image/png", sha256 = hash)
        assertTrue(runCatching { preparePortalImage(dir, item) { bytes } }.isFailure)
        assertEquals(listOf(blocked), dir.listFiles()!!.toList())
    }
}
