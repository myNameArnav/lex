package io.github.mynamearnav.lex.player.ui

import androidx.annotation.OptIn
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Slider
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.media3.common.util.UnstableApi
import io.github.mynamearnav.lex.core.R
import io.github.mynamearnav.lex.data.Preferences
import io.github.mynamearnav.lex.graph
import io.github.mynamearnav.lex.player.Names
import io.github.mynamearnav.lex.player.Playback
import io.github.mynamearnav.lex.player.Turn
import io.github.mynamearnav.lex.ui.common.IconAction
import io.github.mynamearnav.lex.ui.common.Side
import io.github.mynamearnav.lex.data.clock
import io.github.mynamearnav.lex.ui.theme.Lex
import kotlinx.coroutines.delay
import kotlinx.serialization.json.JsonPrimitive
import kotlin.math.abs
import kotlin.math.roundToInt

@Composable
fun TracksPanel(playback: Playback, controls: Controls) {
    val now = playback.now ?: return
    val tracks = playback.tracks
    if (now.file.audio.isNotEmpty()) {
        Heading("Audio")
        for (s in now.file.audio) Choice(Names.track(s), Names.audioDetail(s), tracks.audio?.index == s.index) { if (tracks.audio?.index != s.index) playback.hear(s) }
    }
    Heading("Subtitles")
    val readable = playback.readable()
    Choice("Off", null, tracks.subtitle == null) { playback.read(null) }
    for (s in readable) Choice(
        Names.track(s), if (tracks.subtitle?.index == s.index && tracks.fetching) "Loading…" else Names.subtitleDetail(s), tracks.subtitle?.index == s.index,
    ) { if (tracks.subtitle?.index != s.index) playback.read(s) }
    if (tracks.failed) Text("Couldn’t load these subtitles.", Modifier.padding(horizontal = Side, vertical = 8.dp).semantics { liveRegion = LiveRegionMode.Polite }, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.error)
    if (readable.isEmpty()) return
    HorizontalDivider(Modifier.padding(horizontal = Side, vertical = 8.dp), color = MaterialTheme.colorScheme.outlineVariant)
    Row(Modifier.fillMaxWidth().heightIn(min = 56.dp).padding(start = Side, end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        Text("Timing", Modifier.weight(1f), style = MaterialTheme.typography.titleMedium)
        Stepper(Names.timing(tracks.offset), "Subtitles earlier", "Subtitles later", { playback.shiftSubtitles(tracks.offset - 100) }, { playback.shiftSubtitles(tracks.offset + 100) })
    }
    Way(R.drawable.ic_a_large_small, Panel.Look.title, null) { controls.open(Panel.Look) }
}

/** A value between a minus and a plus, which stay in place whatever it says. */
@Composable
private fun Stepper(value: String, less: String, more: String, onLess: () -> Unit, onMore: () -> Unit) {
    IconAction(R.drawable.ic_minus, less, onLess)
    Text(value, Modifier.widthIn(min = 96.dp).semantics { liveRegion = LiveRegionMode.Polite }, style = MaterialTheme.typography.bodyMedium.tabular, textAlign = TextAlign.Center)
    IconAction(R.drawable.ic_plus, more, onMore)
}

@Composable
fun MorePanel(playback: Playback, controls: Controls, prefs: Preferences, turned: Turn) {
    val now = playback.now ?: return
    val caps by LocalContext.current.graph.preferences.caps.collectAsStateWithLifecycle()
    if (now.chapters.size > 1) Way(R.drawable.ic_list_video, Panel.Chapters.title, null) { controls.open(Panel.Chapters) }
    Way(R.drawable.ic_gauge, Panel.Speed.title, Names.speed(playback.speed)) { controls.open(Panel.Speed) }
    if (caps.transcode && !now.plan.local) Way(R.drawable.ic_sliders_horizontal, Panel.Quality.title, Names.quality(playback.quality)) { controls.open(Panel.Quality) }
    if (now.versions.size > 1) Way(R.drawable.ic_film, Panel.Version.title, Names.version(now.file)) { controls.open(Panel.Version) }
    Way(R.drawable.ic_timer, Panel.Sleep.title, sleepValue(playback)) { controls.open(Panel.Sleep) }
    Way(R.drawable.ic_a_large_small, Panel.Look.title, SubtitleLook.sizes.firstOrNull { it.first == prefs.subSize }?.second) { controls.open(Panel.Look) }
    Way(R.drawable.ic_rotate_cw_square, Panel.Turning.title, turnName(turned)) { controls.open(Panel.Turning) }
    Way(R.drawable.ic_info, Panel.Info.title, null) { controls.open(Panel.Info) }
}

@Composable
private fun sleepValue(playback: Playback): String {
    var tick by remember { mutableIntStateOf(0) }
    LaunchedEffect(Unit) { while (true) { delay(5000); tick++ } }
    tick
    val left = playback.sleep.left()
    return when { playback.sleep.atEnd -> "At the end"; left != null -> "${(left / 60_000.0).roundToInt().coerceAtLeast(1)} min left"; else -> "Off" }
}

@Composable
fun SpeedPanel(playback: Playback) {
    fun set(to: Float) = playback.rate(((to * 20).roundToInt() / 20f).coerceIn(.5f, 2f))
    Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp), Arrangement.Center, Alignment.CenterVertically) {
        Stepper(Names.times(playback.speed), "Slower", "Faster", { set(playback.speed - .05f) }, { set(playback.speed + .05f) })
    }
    for (s in listOf(.5f, .75f, 1f, 1.25f, 1.5f, 1.75f, 2f)) Choice(Names.speed(s), null, abs(playback.speed - s) < .01f) { set(s) }
}

@Composable
fun QualityPanel(playback: Playback) {
    for ((kbps, name) in Names.qualities) Choice(name, if (kbps == 0) "As the file is" else "Up to ${Names.megabits(kbps)}", playback.quality == kbps) { if (playback.quality != kbps) playback.limit(kbps) }
    Small("Lower quality uses less data. Lex converts the video to make it smaller.")
}

@Composable
private fun Small(text: String) = Text(text, Modifier.padding(horizontal = Side, vertical = 8.dp), style = MaterialTheme.typography.bodySmall, color = Lex.colors.faint)

@Composable
fun SleepPanel(playback: Playback, controls: Controls) {
    val sleep = playback.sleep
    var picked by remember { mutableIntStateOf(0) }
    fun pick(minutes: Int, what: () -> Unit) {
        picked = minutes
        what()
        controls.panel = null
        playback.notice = when { sleep.atEnd -> "Pauses at the end"; sleep.on -> "Pauses in $minutes minutes"; else -> "Sleep timer off" }
    }
    Choice("Off", null, !sleep.on) { pick(0, sleep::off) }
    val left = sleep.left()
    if (left != null) Choice("${(left / 60_000.0).roundToInt().coerceAtLeast(1)} minutes left", null, true) { controls.panel = null }
    for (m in listOf(15, 30, 45, 60)) Choice("$m minutes", null, false) { pick(m) { sleep.set(m) } }
    Choice(if (playback.now?.item?.isEpisode == true) "End of the episode" else "End of the movie", null, sleep.atEnd) { pick(0, sleep::endOfTitle) }
}

@Composable
fun ChaptersPanel(playback: Playback, controls: Controls) {
    val chapters = playback.now?.chapters ?: return
    val time by rememberTime(playback, true)
    val on = chapters.indexOfLast { it.start <= time + .25 }
    chapters.forEachIndexed { i, c -> Choice(c.title, clock(c.start), i == on) { playback.seek(c.start); controls.panel = null } }
}

@Composable
fun LookPanel(playback: Playback, prefs: Preferences) {
    val store = LocalContext.current.graph.preferences
    fun failed(e: Throwable) { playback.notice = "Couldn’t save that" }
    Heading("Size")
    for ((key, name) in SubtitleLook.sizes) Choice(name, null, prefs.subSize == key) { store.set("subSize", JsonPrimitive(key), ::failed) }
    Heading("Height")
    var held by remember(prefs.subPos) { mutableFloatStateOf(prefs.subPos.toFloat()) }
    Row(Modifier.fillMaxWidth().padding(horizontal = Side), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
        Slider(
            held, { held = it }, Modifier.weight(1f).semantics { contentDescription = "Height"; stateDescription = heightName(held) }, valueRange = 2f..40f,
            // Near a named height it lands on that, as in Lex on the web.
            onValueChangeFinished = { store.set("subPos", JsonPrimitive(SubtitleLook.heights.firstOrNull { abs(it.first - held) <= 1 }?.first ?: held.roundToInt()), ::failed) },
        )
        Text(heightName(held), Modifier.widthIn(min = 56.dp), style = MaterialTheme.typography.bodyMedium.tabular, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.End)
    }
    Small("To change colors, open your account and choose Subtitle appearance.")
}

private fun heightName(at: Float) = SubtitleLook.heights.firstOrNull { it.first == at.roundToInt() }?.second ?: "${at.roundToInt()}%"

@Composable
fun VersionPanel(playback: Playback, controls: Controls) {
    val now = playback.now ?: return
    for (f in now.versions) Choice(Names.version(f), Names.versionDetail(f), f.id == now.file.id) {
        controls.panel = null
        if (f.id != now.file.id) playback.version(f)
    }
}

private fun turnName(t: Turn) = when (t) { Turn.Usual -> "Automatic"; Turn.Landscape -> "Landscape"; Turn.Portrait -> "Portrait"; Turn.Free -> "With the phone" }

@Composable
fun TurningPanel(turned: Turn, onTurn: (Turn) -> Unit) = Column { for (t in Turn.entries) Choice(turnName(t), null, t == turned) { onTurn(t) } }

@OptIn(UnstableApi::class)
@Composable
fun InfoPanel(playback: Playback) {
    val now = playback.now ?: return
    val plan = now.plan
    var tick by remember { mutableIntStateOf(0) }
    LaunchedEffect(Unit) { while (true) { delay(1000); tick++ } }
    tick
    val video = now.file.info?.streams?.firstOrNull { it.type == "video" }
    val shown = playback.size
    val counters = playback.exo.videoDecoderCounters
    val rows = listOf(
        "Sent as" to Names.method(plan),
        "Why" to plan.reasons.joinToString("\n") { Names.reason(it, "phone") },
        "Picture" to listOfNotNull(
            if (plan.videoCopy || !plan.hls) Names.codec(now.file.vcodec) else "${Names.codec(now.file.vcodec)}, sent as H.264",
            if (shown.width > 0) "${shown.width} × ${shown.height}" else null, video?.frameRate?.takeIf { it > 0 }?.let { "%.3f".format(it).trimEnd('0').trimEnd('.', ',') + " fps" }, now.file.hdr.ifEmpty { null },
        ).joinToString(", "),
        "Sound" to playback.tracks.audio?.let { a -> Names.audioDetail(a) + if (plan.hls && !plan.audioCopy) ", sent as AAC" else "" }.orEmpty(),
        "File" to listOfNotNull(Names.size(now.file.size), (now.file.bitrate / 1000).toInt().takeIf { it > 0 }?.let(Names::megabits)).joinToString(", "),
        "Loaded ahead" to "${(playback.exo.totalBufferedDuration / 1000)} seconds",
        "Dropped frames" to counters?.let { "${it.droppedBufferCount} of ${it.renderedOutputBufferCount + it.droppedBufferCount}" }.orEmpty(),
    )
    for ((name, value) in rows) if (value.isNotEmpty()) Row(Modifier.fillMaxWidth().semantics(mergeDescendants = true) {}.padding(horizontal = Side, vertical = 8.dp), Arrangement.spacedBy(16.dp)) {
        Text(name, Modifier.weight(.38f), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(value, Modifier.weight(.62f), style = MaterialTheme.typography.bodyMedium.tabular)
    }
}
