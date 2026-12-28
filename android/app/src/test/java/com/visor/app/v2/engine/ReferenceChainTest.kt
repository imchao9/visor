package com.visor.app.v2.engine

import org.junit.Assert.*
import org.junit.Test

class ReferenceChainTest {
    @Test fun gapRejectsEvenLateMissingFrameUntilSubmittedIdr() {
        val chain = ReferenceChainGuard()
        assertFalse(chain.accepts(103, false))
        assertTrue(chain.accepts(104, true))
        chain.submitted(104)
        assertFalse(chain.accepts(106, false))
        assertFalse(chain.accepts(105, false))
        assertTrue(chain.accepts(109, true))
        assertFalse(chain.accepts(110, false)) // input buffer unavailable
        chain.submitted(109)
        assertTrue(chain.accepts(110, false))
        chain.submitted(110)
        assertFalse(chain.accepts(110, false))
    }

    @Test fun signedAndUnsignedWrap() {
        val chain = ReferenceChainGuard()
        chain.submitted(Int.MAX_VALUE)
        assertTrue(chain.accepts(Int.MIN_VALUE, false))
        chain.submitted(-1)
        assertTrue(chain.accepts(0, false))
        chain.reset()
        assertFalse(chain.accepts(0, false))
    }

    @Test fun lossAndDecoderShareThrottleAndRetryFailedSend() {
        val pli = PliRequests()
        var sent = 0
        fun send(time: Long) = pli.sendIfDue(time) { sent++; true }
        pli.networkLoss()
        send(1)
        assertEquals(1, sent)
        pli.sync()
        send(120)
        assertEquals(1, sent)
        send(121)
        assertEquals(2, sent)
        assertEquals(1, pli.takeRepairs())
        pli.sync()
        pli.sendIfDue(241) { false }
        send(242)
        assertEquals(3, sent)
    }

    @Test fun relayBudgets() {
        for ((mode, rate) in mapOf(StreamMode.OFFICE to 28000, StreamMode.GAME to 30000, StreamMode.CINEMA to 32000)) {
            assertEquals(rate, relayBudget(mode, true))
            assertEquals(rate - 400, relayBudget(mode, false))
        }
    }
}
