package com.visor.app.ui.screens

import org.junit.Assert.assertEquals
import org.junit.Test

class UsageStatsFormatTest {

    @Test
    fun splitsTotalTokensAndYiBadgeForLargeCounts() {
        val (main, badge) = formatUsageTokenParts(3_580_000_000L)
        assertEquals("3.58B", main)
        assertEquals("(35.8亿)", badge)
    }

    @Test
    fun omitsYiBadgeBelowHundredMillion() {
        val (main, badge) = formatUsageTokenParts(95_400_000L)
        assertEquals("95.40M", main)
        assertEquals("", badge)
    }
}
