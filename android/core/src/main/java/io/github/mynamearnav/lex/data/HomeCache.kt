package io.github.mynamearnav.lex.data

import java.io.File

/**
 * The last home page, which belongs to one person. An answer can arrive after they signed out, so it
 * is only kept while the sign-in is still the one it was asked with.
 * @param signIn tells one sign-in from another. Null while nobody is signed in
 */
class HomeCache(private val file: File, private val signIn: () -> Any?) {
    fun read(): String? = synchronized(this) { if (file.exists()) file.readText() else null }

    /** Call it before asking, and what it gives back with the answer. */
    fun keeper(): (String) -> Unit {
        val asker = signIn()
        return { text -> synchronized(this) { if (asker != null && signIn() == asker) runCatching { file.writeText(text) } } }
    }

    fun clear() { synchronized(this) { file.delete() } }
}
