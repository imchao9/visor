package com.visor.app.v2.engine

import org.junit.Assert.*
import org.junit.Test

class BindQrParserTest {
    @Test fun parsesFullQrUriWithServerAndLan() {
        val parsed = BindQrParser.parse(
            "visor://bind?c=849201&s=https://relay.example.com&l=10.20.40.50:18912"
        )
        assertNotNull(parsed)
        assertEquals("849201", parsed!!.code)
        assertEquals("https://relay.example.com", parsed.serverUrl)
        assertEquals("10.20.40.50:18912", parsed.lanAddr)
    }

    @Test fun parsesPlainSixDigitCodeWithSpacesOrDash() {
        assertEquals(ParsedBindPayload("849201"), BindQrParser.parse("849 201"))
        assertEquals(ParsedBindPayload("123456"), BindQrParser.parse("123-456"))
    }

    @Test fun directAndVisorOnly() {
        assertEquals("123456", BindQrParser.parse("visor://bind?c=123456")?.code)
        assertNull(BindQrParser.parse("other://bind?c=123456"))
        assertEquals("abc", BindQrParser.parse("visor://bind?direct=abc&l=100.67.1.2:18912")?.directNode)
        assertNull(BindQrParser.parse("visor://bind?direct=abc&l=8.8.8.8:18912"))
    }

    @Test fun rejectsInvalidPayloads() {
        assertNull(BindQrParser.parse(""))
        assertNull(BindQrParser.parse("12345"))
        assertNull(BindQrParser.parse("https://example.com/?c=123456"))
        assertNull(BindQrParser.parse("visor://bind?c=abc"))
    }
}
