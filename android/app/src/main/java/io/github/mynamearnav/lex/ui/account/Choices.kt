package io.github.mynamearnav.lex.ui.account

import io.github.mynamearnav.lex.ui.common.Choice
import io.github.mynamearnav.lex.player.ui.SubtitleLook
import io.github.mynamearnav.lex.data.AppSettings
import io.github.mynamearnav.lex.data.Languages
import java.text.Collator
import java.util.Locale

// The same choices as in Lex on the web (web/static/js/substyle.js, ui.js), because both share them.

val Countdowns = listOf(5, 10, 15, 30).map { Choice(it, "$it seconds") }
val SkipsBack = listOf(5, 10, 15, 30).map { Choice(it, "$it seconds") }
val SkipsForward = listOf(10, 15, 30, 60).map { Choice(it, "$it seconds") }

val SubtitleModes = listOf(
    Choice("off", "Off"),
    Choice("auto", "When needed", "For parts in another language"),
    Choice("always", "Always"),
)

val SubtitleColors = SubtitleLook.colours.keys.map { Choice(it, it.replaceFirstChar(Char::uppercase)) }

val SubtitleEdges = listOf(
    Choice("auto", "Automatic", "An outline, unless there is a background"),
    Choice("none", "None"),
    Choice("outline", "Outline"),
    Choice("shadow", "Shadow"),
    Choice("raised", "Raised"),
    Choice("depressed", "Depressed"),
)

/** 0 stands for no background. */
val SubtitleBackgrounds = listOf(Choice(0.0, "None"), Choice(.25, "25%"), Choice(.4, "40%"), Choice(.6, "60%"), Choice(.8, "80%"), Choice(1.0, "Solid"))

val Themes = listOf(Choice(AppSettings.Theme.System, "Same as the phone"), Choice(AppSettings.Theme.Light, "Light"), Choice(AppSettings.Theme.Dark, "Dark"))

private val LANGUAGES = "eng jpn spa fre ger ita hin rus por chi kor ara dut swe pol tur tam tel nor dan fin ukr heb tha vie ind may cze gre hun rum kan mal mar ben".split(' ')

/** What each language is called in the phone's own, in that order. One that was picked elsewhere is there too. */
fun languageChoices(chosen: String?): List<Choice<String?>> {
    val order = Collator.getInstance()
    return (LANGUAGES + phoneLanguage() + listOfNotNull(chosen?.ifEmpty { null })).distinct().map { Choice<String?>(it, languageName(it)) }.sortedWith { a, b -> order.compare(a.label, b.label) }
}

fun languageName(code: String) = Languages.name(code).ifEmpty { code.uppercase() }
fun phoneLanguage() = Languages.toLex(Locale.getDefault().language)
