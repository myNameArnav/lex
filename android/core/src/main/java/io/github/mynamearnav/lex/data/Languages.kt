package io.github.mynamearnav.lex.data

import java.util.Locale

/** Lex tags languages with ISO 639-2/B; Android wants BCP 47 and gives ISO 639-2/T. */
object Languages {
    private val bToT = mapOf("fre" to "fra", "ger" to "deu", "chi" to "zho", "dut" to "nld", "cze" to "ces", "gre" to "ell", "rum" to "ron", "may" to "msa", "per" to "fas", "ice" to "isl", "mac" to "mkd", "slo" to "slk", "wel" to "cym", "alb" to "sqi", "arm" to "hye", "baq" to "eus", "bur" to "mya", "geo" to "kat", "tib" to "bod")
    private val tToB = bToT.entries.associate { (b, t) -> t to b }
    private val twoLetter by lazy { Locale.getISOLanguages().associateBy { runCatching { Locale.forLanguageTag(it).isO3Language }.getOrDefault("") } }

    /** ger → de */
    fun toTag(lex: String): String {
        val t = bToT[lex] ?: lex
        return twoLetter[t] ?: t
    }

    /** de or deu → ger */
    fun toLex(tag: String): String {
        if (tag.isEmpty()) return ""
        val t = runCatching { Locale.forLanguageTag(tag).isO3Language }.getOrDefault("").ifEmpty { tag }
        return tToB[t] ?: t
    }

    /** ger → German, in the phone's language. Empty when it isn't known. */
    fun name(lex: String): String {
        if (lex.isEmpty() || lex == "und") return ""
        val shown = Locale.forLanguageTag(toTag(lex)).displayLanguage
        return if (shown.equals(lex, true)) "" else shown.replaceFirstChar { it.uppercase() }
    }
}
