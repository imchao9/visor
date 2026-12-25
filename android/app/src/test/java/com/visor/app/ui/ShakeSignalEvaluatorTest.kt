package com.visor.app.ui

import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.sin
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ShakeSignalEvaluatorTest {
    private val evaluator = ShakeSignalEvaluator().apply { reset(1_000L) }

    @Test
    fun singleStrongBumpDoesNotTriggerAcrossConsecutiveSamples() {
        listOf(28f, 33f, 26f).forEachIndexed { index, acceleration ->
            assertFalse(evaluator.onLinearAcceleration(acceleration, 0f, 0f, 2_000L + index * 20L))
        }
    }

    @Test
    fun repeatedSameDirectionImpactsDoNotTrigger() {
        repeat(8) { index ->
            assertFalse(evaluator.onLinearAcceleration(18f, 0f, 0f, 2_000L + index * 180L))
        }
    }

    @Test
    fun slowRotationDoesNotTriggerOnRawAccelerometer() {
        for (index in 0..15) {
            val angle = index * PI / 30
            val x = (9.81 * sin(angle)).toFloat()
            val y = (9.81 * cos(angle)).toFloat()
            assertFalse(evaluator.onRawAccelerometer(x, y, 0f, 2_000L + index * 20L))
        }
    }

    @Test
    fun wristFlickWithOneReversalDoesNotTrigger() {
        assertFalse(evaluator.onLinearAcceleration(22f, 0f, 0f, 2_000L))
        assertFalse(evaluator.onLinearAcceleration(-22f, 0f, 0f, 2_150L))
        assertFalse(evaluator.onLinearAcceleration(0f, 0f, 0f, 2_300L))
    }

    @Test
    fun warmupStartsWithFirstSampleAfterResetAndDiscardsItsPeaks() {
        evaluator.reset()
        assertEquals(List(4) { false }, linearShake(10_000L, gapMs = 100L))
        assertEquals(oneTrigger, linearShake(10_450L))
    }

    @Test
    fun fourAlternatingLinearPeaksTriggerExactlyOnce() {
        assertEquals(oneTrigger, linearShake(2_000L))
        assertFalse(evaluator.onLinearAcceleration(18f, 0f, 0f, 2_600L))
    }

    @Test
    fun fourAlternatingRawPeaksTriggerExactlyOnce() {
        evaluator.reset()
        val triggers = mutableListOf<Long>()

        // Keep the sensor sampling between the peaks, including throughout warmup.
        for (timeMs in 1_000L..2_640L step 20L) {
            val sinceFirstPeak = timeMs - 2_000L
            val x = if (sinceFirstPeak >= 0L && sinceFirstPeak % 160L == 0L) {
                if (sinceFirstPeak % 320L == 0L) 20f else -20f
            } else {
                0f
            }
            if (evaluator.onRawAccelerometer(x, 9.81f, 0f, timeMs)) triggers.add(timeMs)
        }

        assertEquals(listOf(2_480L), triggers)
    }

    @Test
    fun cooldownSuppressesAnotherShakeThenAllowsOneAfter4600Ms() {
        assertEquals(oneTrigger, linearShake(2_000L))
        assertEquals(List(4) { false }, linearShake(2_600L))
        assertEquals(oneTrigger, linearShake(7_050L))
    }

    @Test
    fun excessiveGapBetweenPeaksBreaksTheSequence() {
        assertEquals(List(4) { false }, linearShake(2_000L, gapMs = 421L))
    }

    @Test
    fun expiredPeaksSlideOutAndTheMostRecentFourCanStillTrigger() {
        assertEquals(List(4) { false }, linearShake(2_000L, gapMs = 400L))
        assertTrue(evaluator.onLinearAcceleration(18f, 0f, 0f, 3_300L))
    }

    @Test
    fun strongerSampleRefinesPeakDirectionAndKeepsItsOriginalTime() {
        assertFalse(evaluator.onLinearAcceleration(18f, 0f, 0f, 2_000L))
        assertFalse(evaluator.onLinearAcceleration(15f, 26f, 0f, 2_070L))
        assertFalse(evaluator.onLinearAcceleration(0f, -18f, 0f, 2_100L))
        assertFalse(evaluator.onLinearAcceleration(0f, 18f, 0f, 2_250L))
        assertTrue(evaluator.onLinearAcceleration(0f, -18f, 0f, 2_400L))
    }

    @Test
    fun orthogonalPeakBreaksTheSequence() {
        assertFalse(evaluator.onLinearAcceleration(18f, 0f, 0f, 2_000L))
        assertFalse(evaluator.onLinearAcceleration(-18f, 0f, 0f, 2_150L))
        assertFalse(evaluator.onLinearAcceleration(0f, 18f, 0f, 2_300L))
        assertFalse(evaluator.onLinearAcceleration(0f, -18f, 0f, 2_450L))
        assertFalse(evaluator.onLinearAcceleration(0f, 18f, 0f, 2_600L))
        assertTrue(evaluator.onLinearAcceleration(0f, -18f, 0f, 2_750L))
    }

    @Test
    fun timedResetPreservesCooldownAndZeroResetClearsIt() {
        assertEquals(oneTrigger, linearShake(2_000L))
        evaluator.reset(2_500L)
        assertEquals(List(4) { false }, linearShake(3_000L))

        evaluator.reset()
        assertFalse(evaluator.onLinearAcceleration(0f, 0f, 0f, 3_500L))
        assertEquals(oneTrigger, linearShake(4_000L))
    }

    @Test
    fun staleRawSamplesAreIgnoredAndSensorStallResetsFilterAndPeaks() {
        val rawEvaluator = ShakeSignalEvaluator(
            ShakeDetectionConfig(requiredReversals = 1, maxPeakGapMs = 800L)
        ).apply { reset(1_000L) }

        assertFalse(rawEvaluator.onRawAccelerometer(0f, 9.81f, 0f, 2_000L))
        assertFalse(rawEvaluator.onRawAccelerometer(20f, 9.81f, 0f, 2_020L))
        assertFalse(rawEvaluator.onRawAccelerometer(-40f, 9.81f, 0f, 2_020L))
        assertFalse(rawEvaluator.onRawAccelerometer(-40f, 9.81f, 0f, 2_010L))
        assertFalse(rawEvaluator.onRawAccelerometer(-20f, 9.81f, 0f, 2_520L))
        assertFalse(rawEvaluator.onRawAccelerometer(-40f, 9.81f, 0f, 2_540L))
        assertFalse(rawEvaluator.onRawAccelerometer(-20f, 9.81f, 0f, 2_670L))
        assertTrue(rawEvaluator.onRawAccelerometer(0f, 9.81f, 0f, 2_690L))
    }

    private val oneTrigger = listOf(false, false, false, true)

    private fun linearShake(startMs: Long, gapMs: Long = 150L): List<Boolean> = List(4) { index ->
        val x = if (index % 2 == 0) 18f else -18f
        evaluator.onLinearAcceleration(x, 0f, 0f, startMs + index * gapMs)
    }
}
