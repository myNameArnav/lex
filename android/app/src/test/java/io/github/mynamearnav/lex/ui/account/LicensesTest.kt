package io.github.mynamearnav.lex.ui.account

import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class LicensesTest {
    @Test fun `every part has the text of its license`() {
        val all = Licenses(File("src/main/res/raw/licenses.txt").readText())
        assertTrue(all.parts.size > 10)
        for (part in all.parts) assertTrue(part.name, all.texts[part.license].orEmpty().length > 200)
    }
}
