package io.github.mynamearnav.lex.data

import android.content.SharedPreferences
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Test

class AccountStoreTest {
    private val saved = Notes()
    private val me = Me(User(7, "sam"), serverName = "Attic")

    @Test fun `an older TV app's sign-in carries over, once`() {
        val old = Notes("base" to "http://192.168.1.10:8420", "token" to "abc", "tip" to true)
        val account = AccountStore(saved, old).current.value!!
        assertEquals("http://192.168.1.10:8420" to "abc", account.url to account.token)
        assertEquals(0L, account.userId)
        assertEquals(setOf("tip"), old.all.keys)
        // It is the same sign-in after a restart.
        assertEquals(account, AccountStore(saved, old).current.value)
    }

    @Test fun `without a token only the address carries over`() {
        val store = AccountStore(saved, Notes("base" to "http://lex.example.com"))
        assertNull(store.current.value)
        assertEquals("http://lex.example.com", store.lastUrl)
    }

    @Test fun `it doesn't replace a newer sign-in, or bring back one that ended`() {
        val store = AccountStore(saved, Notes())
        val here = Account("http://a", "new", 1, "kim")
        store.set(here)
        assertEquals(here, AccountStore(saved, Notes("base" to "http://b", "token" to "old")).current.value)
        store.set(null)
        assertNull(AccountStore(saved, Notes("base" to "http://b", "token" to "old")).current.value)
    }

    @Test fun `who it is gets filled in for the same sign-in only`() {
        val store = AccountStore(saved, Notes("base" to "http://a", "token" to "abc"))
        val asker = store.current.value!!
        store.know(asker, me)
        val known = store.current.value!!
        assertEquals(listOf(7L, "sam", "Attic", asker.signedInAt, "abc"), listOf(known.userId, known.userName, known.serverName, known.signedInAt, known.token))

        val other = Account("http://a", "def", 9, "kim", signedInAt = asker.signedInAt + 1)
        store.set(other)
        store.know(asker, me)
        assertEquals(other, store.current.value)
        store.set(null)
        store.know(asker, me)
        assertNull(store.current.value)
        assertFalse(saved.contains("account"))
    }
}

/** Saved settings that live in memory. */
internal class Notes(vararg first: Pair<String, Any>) : SharedPreferences {
    private val all = mutableMapOf(*first)
    override fun getAll() = all.toMutableMap()
    override fun getString(key: String, or: String?) = all[key] as String? ?: or
    override fun contains(key: String) = key in all
    override fun edit() = object : SharedPreferences.Editor {
        private val changes = mutableListOf<() -> Unit>()
        private fun later(change: () -> Unit) = apply { changes += change }
        override fun putString(key: String, to: String?) = later { if (to == null) all -= key else all[key] = to }
        override fun remove(key: String) = later { all -= key }
        override fun clear() = later { all.clear() }
        override fun commit(): Boolean { changes.forEach { it() }; return true }
        override fun apply() { commit() }
        override fun putStringSet(key: String, to: Set<String>?) = throw NotImplementedError()
        override fun putInt(key: String, to: Int) = throw NotImplementedError()
        override fun putLong(key: String, to: Long) = throw NotImplementedError()
        override fun putFloat(key: String, to: Float) = throw NotImplementedError()
        override fun putBoolean(key: String, to: Boolean) = throw NotImplementedError()
    }
    override fun getStringSet(key: String, or: Set<String>?) = throw NotImplementedError()
    override fun getInt(key: String, or: Int) = throw NotImplementedError()
    override fun getLong(key: String, or: Long) = throw NotImplementedError()
    override fun getFloat(key: String, or: Float) = throw NotImplementedError()
    override fun getBoolean(key: String, or: Boolean) = throw NotImplementedError()
    override fun registerOnSharedPreferenceChangeListener(l: SharedPreferences.OnSharedPreferenceChangeListener) = Unit
    override fun unregisterOnSharedPreferenceChangeListener(l: SharedPreferences.OnSharedPreferenceChangeListener) = Unit
}
