package io.github.mynamearnav.lex.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ServerAddressTest {
    private fun guess(typed: String) = ServerAddress.guesses(typed).map { it.toString().removeSuffix("/") }

    @Test fun `a bare host tries https, then Lex's port, then http`() {
        assertEquals(listOf("https://192.168.1.10", "http://192.168.1.10:8420", "http://192.168.1.10"), guess("192.168.1.10"))
        assertEquals(listOf("https://box.tail1234.ts.net", "http://box.tail1234.ts.net:8420", "http://box.tail1234.ts.net"), guess("box.tail1234.ts.net"))
        assertEquals("https://pi", guess("pi").first())
    }

    @Test fun `a port is kept`() {
        assertEquals(listOf("https://192.168.1.10:8420", "http://192.168.1.10:8420"), guess("192.168.1.10:8420"))
        assertEquals(listOf("https://pi:9000", "http://pi:9000"), guess("pi:9000/"))
    }

    @Test fun `a scheme is kept`() {
        assertEquals(listOf("https://lex.example.com"), guess("https://lex.example.com"))
        assertEquals(listOf("https://lex.example.com:8443"), guess("HTTPS://Lex.Example.com:8443"))
        assertEquals(listOf("http://pi", "http://pi:8420"), guess("http://pi"))
        assertEquals(listOf("http://pi:81"), guess("http://pi:81"))
    }

    @Test fun `spaces, slashes, paths and slips don't matter`() {
        assertEquals(guess("192.168.1.10"), guess("  192.168.1. 10 / "))
        assertEquals(listOf("https://lex.example.com"), guess("https://lex.example.com/#/title/12?x=1"))
        assertEquals(guess("lex.example.com"), guess("lex.example.com/web/"))
        assertEquals(listOf("https://lex.example.com"), guess("https:/lex.example.com"))
        assertEquals(listOf("https://lex.example.com"), guess("https//lex.example.com"))
        assertEquals(guess("pi"), guess("pi:"))
        assertEquals(listOf("https://lex.example.com"), guess("https://sam:secret@lex.example.com"))
        assertEquals(guess("pi"), guess("\u200Epi"))
    }

    @Test fun `ipv6 works with and without brackets`() {
        assertEquals(listOf("https://[fd00::5]", "http://[fd00::5]:8420", "http://[fd00::5]"), guess("fd00::5"))
        assertEquals(listOf("https://[fd00::5]:8420", "http://[fd00::5]:8420"), guess("[fd00::5]:8420"))
    }

    @Test fun `what can't be an address gives nothing`() {
        for (bad in listOf("", "   ", "/", "ftp://pi", "https://", "pi:99999", "my server!<>")) assertEquals(bad, emptyList<String>(), guess(bad))
    }

    @Test fun `short leaves out what goes without saying`() {
        assertEquals("lex.example.com", ServerAddress.short("https://lex.example.com"))
        assertEquals("10.0.2.2:8420", ServerAddress.short("http://10.0.2.2:8420"))
        assertEquals("[fd00::5]:8420", ServerAddress.short("http://[fd00::5]:8420"))
    }

    @Test fun `local and Tailscale hosts are told apart from the internet`() {
        for (h in listOf("192.168.0.4", "10.0.2.2", "172.20.1.1", "169.254.3.3", "fd00::5", "fe80::1", "pi", "lex.local", "nas.lan")) assertTrue(h, ServerAddress.isLocal(h))
        for (h in listOf("172.32.1.1", "8.8.8.8", "lex.example.com", "100.90.1.2", "2001:db8::1")) assertFalse(h, ServerAddress.isLocal(h))
        assertTrue(ServerAddress.isTailnet("100.90.1.2"))
        assertTrue(ServerAddress.isTailnet("pi.tail1234.ts.net"))
        assertFalse(ServerAddress.isTailnet("100.1.1.2"))
        assertFalse(ServerAddress.isTailnet("example.com"))
    }
}
