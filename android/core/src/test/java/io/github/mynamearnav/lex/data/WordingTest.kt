package io.github.mynamearnav.lex.data

import org.junit.Assert.assertEquals
import org.junit.Test
import java.io.IOException

class WordingTest {
    @Test fun `the server's reason is shown as it is, and a lost connection as such`() {
        assertEquals("Too many devices.", Refusal(429, "too many devices.").plainly())
        assertEquals("Can’t reach your Lex server.", IOException("timeout").plainly())
    }

    @Test fun `a refused sign-in says what to do`() {
        assertEquals("That name and password don’t match.", Refusal(401, "Invalid username or password").whyNoSignIn())
        assertEquals("Transcoding is off", Refusal(422, "transcoding is off").whyNoSignIn())
    }

    @Test fun `an address without Lex names the device it is typed on`() {
        assertEquals("192.168.1.10 doesn’t answer. Is this TV on the same network?", Miss.Silent.words("192.168.1.10", "TV"))
        assertEquals("This phone is offline.", Miss.Offline.words("lex.example.com", "phone"))
        assertEquals("Type the address of your server.", Miss.NoSuchAddress.words(" ", "TV"))
    }
}
