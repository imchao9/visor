package com.visor.app.data

import org.junit.Assert.*
import org.junit.Test

class RecentMediaHelperTest {
    @Test fun filtersPendingTrashedAndVisorSavedPhotos() {
        val now = 1_700_000_000L
        val candidates = listOf(
            RecentMediaCandidate(1L, "content://media/1", "Screenshot_1.png", "Pictures/Screenshots/", "image/png", now - 30),
            RecentMediaCandidate(2L, "content://media/2", "Screenshot_mac.png", "Pictures/Visor/", "image/png", now - 20),
            RecentMediaCandidate(3L, "content://media/3", "IMG_pending.jpg", "DCIM/Camera/", "image/jpeg", now - 10, isPending = true),
            RecentMediaCandidate(4L, "content://media/4", "IMG_trashed.jpg", "DCIM/Camera/", "image/jpeg", now - 5, isTrashed = true),
            RecentMediaCandidate(5L, "content://media/5", "IMG_camera.jpg", "DCIM/Camera/", "image/jpeg", now - 45)
        )

        val selected = selectRecentMedia(candidates, nowSec = now, limit = 10)
        assertEquals(listOf(1L, 5L), selected.map { it.id })
        assertTrue(selected[0].isScreenshot)
        assertFalse(selected[1].isScreenshot)
    }

    @Test fun enforcesLimitAndDescendingOrderWithIdTieBreaker() {
        val now = 1_700_000_000L
        val candidates = (1L..15L).map { idx ->
            RecentMediaCandidate(
                id = idx,
                uriString = "content://media/$idx",
                displayName = "photo_$idx.jpg",
                relativePath = "DCIM/Camera/",
                mimeType = "image/jpeg",
                dateAddedSec = now - (if (idx <= 3L) 50L else idx * 10L)
            )
        }

        val selected = selectRecentMedia(candidates, nowSec = now, limit = 10)
        assertEquals(10, selected.size)
        // idx=4 -> now-40 is newest; then idx=5, 3, 2, 1 all at now-50 ordered by id descending
        assertEquals(listOf(4L, 5L, 3L, 2L, 1L, 6L, 7L, 8L, 9L, 10L), selected.map { it.id })
    }

    @Test fun screenshotBadgeAndPortalWindowBoundaries() {
        val now = 1_700_000_000L
        val recentShot = RecentMediaItem(1L, "u1", "截屏_01.png", "DCIM/Screenshots/", "image/png", now - 300L, isScreenshot = true)
        val staleShot = RecentMediaItem(2L, "u2", "截屏_02.png", "DCIM/Screenshots/", "image/png", now - 301L, isScreenshot = true)
        val futureShot = RecentMediaItem(3L, "u3", "截屏_03.png", "DCIM/Screenshots/", "image/png", now + 5L, isScreenshot = true)
        val normalPhoto = RecentMediaItem(4L, "u4", "IMG_01.jpg", "DCIM/Camera/", "image/jpeg", now - 600L, isScreenshot = false)
        val oldPhoto = RecentMediaItem(5L, "u5", "IMG_02.jpg", "DCIM/Camera/", "image/jpeg", now - 601L, isScreenshot = false)

        assertTrue(isScreenshotBadgeEligible(recentShot, now))
        assertFalse(isScreenshotBadgeEligible(staleShot, now))
        assertFalse(isScreenshotBadgeEligible(futureShot, now))
        assertFalse(isScreenshotBadgeEligible(normalPhoto, now))

        assertTrue(isPortalQuickPhotoEligible(recentShot, now))
        assertTrue(isPortalQuickPhotoEligible(staleShot, now))
        assertTrue(isPortalQuickPhotoEligible(normalPhoto, now))
        assertFalse(isPortalQuickPhotoEligible(oldPhoto, now))
        assertFalse(isPortalQuickPhotoEligible(futureShot, now))
    }

    @Test fun maxAgeFilterAppliesToPortalQuery() {
        val now = 1_700_000_000L
        val candidates = listOf(
            RecentMediaCandidate(1L, "u1", "old.jpg", "DCIM/Camera/", "image/jpeg", now - 700L),
            RecentMediaCandidate(2L, "u2", "fresh.png", "Pictures/Screenshots/", "image/png", now - 120L)
        )
        val portal = selectRecentMedia(candidates, nowSec = now, limit = 1, maxAgeSec = PORTAL_RECENT_PHOTO_WINDOW_SEC)
        assertEquals(listOf(2L), portal.map { it.id })
        assertTrue(portal.single().isScreenshot)
    }

    @Test fun computesPowerOfTwoSampleSizeSafely() {
        assertEquals(1, computeThumbnailSampleSize(0, 100, 180))
        assertEquals(1, computeThumbnailSampleSize(180, 180, 180))
        assertEquals(1, computeThumbnailSampleSize(300, 400, 180))
        assertEquals(2, computeThumbnailSampleSize(400, 600, 180))
        assertEquals(16, computeThumbnailSampleSize(3000, 4000, 180))
        assertEquals(32, computeThumbnailSampleSize(6000, 8000, 180))
    }

    @Test fun distinguishesFullAndPartialAndroid14ImagePermissions() {
        assertEquals(ImageAccessLevel.FULL, resolveImageAccessLevel(sdkInt = 35, fullImagesGranted = true, visualUserSelectedGranted = false))
        assertEquals(ImageAccessLevel.FULL, resolveImageAccessLevel(sdkInt = 35, fullImagesGranted = true, visualUserSelectedGranted = true))
        assertEquals(ImageAccessLevel.PARTIAL, resolveImageAccessLevel(sdkInt = 34, fullImagesGranted = false, visualUserSelectedGranted = true))
        assertEquals(ImageAccessLevel.NONE, resolveImageAccessLevel(sdkInt = 33, fullImagesGranted = false, visualUserSelectedGranted = true))
        assertEquals(ImageAccessLevel.NONE, resolveImageAccessLevel(sdkInt = 35, fullImagesGranted = false, visualUserSelectedGranted = false))
    }
}
