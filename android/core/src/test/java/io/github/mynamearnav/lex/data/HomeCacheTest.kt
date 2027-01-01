package io.github.mynamearnav.lex.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class HomeCacheTest {
    @get:Rule val folder = TemporaryFolder()
    private var signIn: Long? = 1
    private val cache by lazy { HomeCache(folder.root.resolve("home.json")) { signIn } }

    @Test fun `an answer is kept`() {
        cache.keeper()("mine")
        assertEquals("mine", cache.read())
    }

    @Test fun `an answer that comes after signing out is not`() {
        val keep = cache.keeper()
        signIn = null
        cache.clear()
        keep("mine")
        assertNull(cache.read())
        signIn = 2
        keep("mine")
        assertNull(cache.read())
    }
}
