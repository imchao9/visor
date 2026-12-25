package com.visor.app.v2.engine

import org.junit.Assert.*
import org.junit.Test

class StreamProtocolTest {
    @Test fun negotiation() {
        assertEquals("HELLO fixture 1 60 22000 3840 codec=hevc audio=1 fec=1 vd=1440x3200@2",
            StreamProtocol.hello("fixture", 1, 60, 22000, 3840, "hevc", true, true, "1440x3200@2"))
        val ack = StreamProtocol.parseAck("ACK 1 3200 1440 INACK V2 CODEC=hevc AUDIO=1 FEC=1 MIC=1 VD=1")!!
        assertTrue(ack.audio && ack.fec && ack.mic && ack.vd && ack.inAck && ack.v2)
        assertEquals("hevc", ack.codec)
        val old = StreamProtocol.parseAck("ACK 1 1920 1080 INACK")!!
        assertEquals("h264", old.codec)
        assertFalse(old.audio || old.mic || old.fec || old.v2)
        assertNull(StreamProtocol.parseAck("ACK 1 0 0"))
        assertNull(StreamProtocol.parseAck("ACK 1 3200 1440 V2 CODEC=unknown"))
    }

    @Test fun extendedDisplaySpecMatchesOrientationAndPortraitSplit() {
        assertEquals(
            "2160x2700@2",
            StreamSettings(StreamMode.OFFICE, DisplayPreset.AUTO_FIT, landscape = false, portraitSplit = true).vd
        )
        assertEquals(
            "1600x3200@2",
            StreamSettings(StreamMode.OFFICE, DisplayPreset.AUTO_FIT, landscape = false, portraitSplit = false).vd
        )
        assertEquals(
            "3840x2160@2",
            StreamSettings(StreamMode.OFFICE, DisplayPreset.AUTO_FIT, landscape = true, portraitSplit = true).vd
        )
        assertEquals(
            "off",
            StreamSettings(StreamMode.OFFICE, DisplayPreset.MAC_SCREEN, landscape = false, portraitSplit = true).vd
        )
    }

    @Test fun pingAndSkydive() {
        assertEquals("PING fixture 120", StreamProtocol.ping("fixture", 120))
        assertEquals(17, StreamProtocol.pongRtt("PONG 120", 137, 120))
        assertNull(StreamProtocol.pongRtt("PONG 119", 137, 120))
        assertEquals(17, StreamProtocol.pongRtt("PONG", 137, 120))
        for (cmd in listOf("START", "STOP", "TOGGLE")) {
            assertEquals("SKYDIVE fixture $cmd", StreamProtocol.skydive("fixture", cmd))
            assertEquals(cmd, StreamProtocol.skydiveAck("SKYDIVE_ACK $cmd"))
        }
        assertEquals("SKYDIVE fixture TEXT 帮我打开哔哩哔哩", StreamProtocol.skydive("fixture", "TEXT 帮我打开哔哩哔哩"))
        assertEquals("START MIC=0", StreamProtocol.skydiveAck("SKYDIVE_ACK START MIC=0"))
    }

    @Test fun retriesKeepOriginalBytesAndStopAfterAckOrLimit() {
        val q = InputRetries()
        val payload = byteArrayOf(1, 2, 3)
        q.track(1, payload, 0)
        q.track(2, byteArrayOf(4), 0)
        q.acknowledge(2)
        var sent = 0
        for (time in listOf(74L, 75L, 150L, 165L, 255L, 345L)) {
            q.retryDue(time) {
                assertSame(payload, it)
                sent++
            }
        }
        assertEquals(3, sent)
        assertTrue(q.isEmpty())
    }

    @Test fun idleDesktopAndFrameWrapDoNotCreateLoss() {
        val loss = FrameLoss()
        loss.record(-1)
        assertEquals(0f, loss.sample(1))
        repeat(30) { assertEquals(0f, loss.sample(0)) }
        loss.record(0)
        assertEquals(0f, loss.sample(1))
        loss.record(2)
        assertEquals(0.5f, loss.sample(1))
    }

    @Test fun localSyncDoesNotCountAsLoss() {
        val pli = PliRequests()
        val c = BitrateController()
        repeat(10) { second ->
            repeat(5) { pli.sync(); assertTrue(pli.consume()) }
            assertEquals(22000, c.next(22000, 22000, pli.takeRepairs(), 0f, second * 1000L))
        }
        pli.networkLoss()
        pli.sync()
        assertTrue(pli.consume())
        assertFalse(pli.consume())
        assertEquals(1, pli.takeRepairs())
    }

    @Test fun consecutiveLossCooldownAndRecovery() {
        val c = BitrateController()
        var rate = 22000
        fun tick(second: Int, repairs: Int = 0, loss: Float = 0f): Int {
            rate = c.next(rate, 22000, repairs, loss, second * 1000L)
            return rate
        }
        assertEquals(22000, tick(1, 3))
        assertEquals(22000, tick(2, 3))
        assertEquals(22000, tick(3, 2, 0.039f))
        assertEquals(22000, tick(4, 3))
        assertEquals(22000, tick(5, 3))
        assertEquals(18700, tick(6, loss = 0.04f))
        for (s in 7..11) assertEquals(18700, tick(s, 3))
        assertEquals(15895, tick(12, 3))
        for (s in 13..17) assertEquals(15895, tick(s))
        assertEquals(18095, tick(18))
        assertEquals("BITRATE fixture 18095", String(StreamProtocol.bitrate("fixture", rate)))
    }

    @Test fun routesAndModes() {
        for (ip in listOf("100.64.0.1", "100.127.255.255")) assertEquals("TAILSCALE", StreamProtocol.transport(ip))
        for (ip in listOf("100.63.0.1", "100.128.0.1", "172.32.0.1")) assertEquals("DIRECT", StreamProtocol.transport(ip))
        for (ip in listOf("10.0.0.1", "172.31.0.1", "192.168.1.1")) assertEquals("LAN", StreamProtocol.transport(ip))
        val settings = StreamSettings(StreamMode.OFFICE, DisplayPreset.AUTO_FIT, false)
        assertEquals("1600x3200@2", settings.vd)
        assertEquals("3840x2160@2", settings.copy(landscape = true).vd)
        assertEquals("off", settings.copy(preset = DisplayPreset.MAC_SCREEN).vd)
        assertEquals(listOf(28000, 42000, 38000), StreamMode.entries.map { settings.copy(mode = it).bitrate("LAN") })
        assertEquals(listOf(16000, 22000, 20000), StreamMode.entries.map { settings.copy(mode = it).bitrate("TAILSCALE") })
        assertEquals(120, settings.copy(mode = StreamMode.GAME, gameFps = 144).fps)
        assertEquals(90, settings.copy(targetFps = 90).fps)
        assertEquals(120, settings.copy(targetFps = 120).fps)
        assertEquals(2, settings.copy(displayIndex = 2).displayIndex)
    }
}
