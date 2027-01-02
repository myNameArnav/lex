package io.github.mynamearnav.lex.data

import androidx.compose.runtime.Immutable
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject

/*
 * What Lex sends (web/types/api.gen.d.ts). It leaves out fields that are zero, empty or false,
 * so everything has a default. Media times are seconds; dates are Unix seconds.
 */

@Immutable @Serializable
data class UserData(
    val position: Double = 0.0,
    val played: Boolean = false,
    val playCount: Int = 0,
    val lastPlayed: Long = 0,
    val favorite: Boolean = false,
    val watchlist: Boolean = false,
)

@Immutable @Serializable
data class Person(val name: String = "", val role: String = "", val image: String = "")

@Immutable @Serializable
data class Item(
    val id: Long = 0,
    val libraryId: Long = 0,
    /** movie, show, season or episode */
    val kind: String = "",
    val parentId: Long = 0,
    val showId: Long = 0,
    val showTitle: String = "",
    val title: String = "",
    val originalTitle: String = "",
    val year: Int = 0,
    val season: Int = 0,
    val episode: Int = 0,
    val episodeEnd: Int = 0,
    val overview: String = "",
    val tagline: String = "",
    val rating: Double = 0.0,
    val contentRating: String = "",
    val genres: List<String> = emptyList(),
    val cast: List<Person> = emptyList(),
    val studios: List<String> = emptyList(),
    val premiere: String = "",
    val duration: Double = 0.0,
    val addedAt: Long = 0,
    val updatedAt: Long = 0,
    val metaStatus: Int = 0,
    val userData: UserData? = null,
    /** Episodes in a show or season, and how many of them are left to watch. */
    val childCount: Int = 0,
    val unplayedCount: Int = 0,
) {
    val isShow get() = kind == "show"
    val isSeason get() = kind == "season"
    val isEpisode get() = kind == "episode"
    val isMovie get() = kind == "movie"
    /** Something that plays, and not a shelf of things that do. */
    val isPlayable get() = isMovie || isEpisode

    val watched get() = if (isPlayable) userData?.played == true else childCount > 0 && unplayedCount == 0
    val position get() = userData?.position ?: 0.0
    /** How far along it is, or null when it isn't being watched. */
    val progress: Float? get() = if (isPlayable && position > 0 && duration > 0) (position / duration).toFloat().coerceIn(0f, 1f) else null
}

@Immutable @Serializable
data class Library(val id: Long = 0, val name: String = "", /** movies, shows or mixed */ val kind: String = "", val lastScan: Long = 0, val itemCount: Int = 0)

@Immutable @Serializable
data class HomeRow(val id: String = "", val title: String = "", /** landscape or poster */ val kind: String = "", val libraryId: Long = 0, val items: List<Item> = emptyList())

@Immutable @Serializable
data class Home(val rows: List<HomeRow> = emptyList(), val libraries: List<Library> = emptyList())

@Immutable @Serializable
data class Stream(
    /** Its number in the file, used wherever a track is named. Not its place in a list. */
    val index: Int = 0,
    /** video, audio or subtitle */
    val type: String = "",
    val codec: String = "",
    val profile: String = "",
    val bitDepth: Int = 0,
    val width: Int = 0,
    val height: Int = 0,
    val frameRate: Double = 0.0,
    val hdr: String = "",
    val channels: Int = 0,
    val bitrate: Long = 0,
    /** ISO 639-2/B, such as ger and fre. See [Languages]. */
    val language: String = "",
    val title: String = "",
    val default: Boolean = false,
    val forced: Boolean = false,
    val textSub: Boolean = false,
    val external: Boolean = false,
    val downloaded: Boolean = false,
)

@Immutable @Serializable
data class Chapter(val start: Double = 0.0, val end: Double = 0.0, val title: String = "")

@Immutable @Serializable
data class MediaInfo(val streams: List<Stream> = emptyList(), val chapters: List<Chapter> = emptyList())

@Immutable @Serializable
data class MediaFile(
    val id: Long = 0,
    val itemId: Long = 0,
    val name: String = "",
    val edition: String = "",
    val part: Int = 0,
    val size: Long = 0,
    val mtime: Long = 0,
    val container: String = "",
    val duration: Double = 0.0,
    val bitrate: Long = 0,
    val width: Int = 0,
    val height: Int = 0,
    val vcodec: String = "",
    val acodec: String = "",
    val hdr: String = "",
    val unreadable: Boolean = false,
    /** Every subtitle: in the file, beside it, and downloaded. */
    val subtitles: List<Stream>? = null,
    val info: MediaInfo? = null,
) {
    val audio get() = info?.streams.orEmpty().filter { it.type == "audio" }
}

@Immutable @Serializable
data class Segment(/** intro or credits */ val kind: String = "", val start: Double = 0.0, val end: Double = 0.0)

@Immutable @Serializable
data class Extra(/** A file id. */ val id: Long = 0, val type: String = "", val title: String = "", val duration: Double = 0.0)

@Immutable @Serializable
data class CollectionRef(val id: Long = 0, val name: String = "")

@Immutable @Serializable
data class Detail(
    val item: Item = Item(),
    val segments: List<Segment> = emptyList(),
    val files: List<MediaFile> = emptyList(),
    val children: List<Item> = emptyList(),
    val collection: CollectionRef? = null,
    val extras: List<Extra> = emptyList(),
    val show: Item? = null,
    val season: Item? = null,
    val prev: Item? = null,
    val next: Item? = null,
    val nextEpisode: Item? = null,
)

@Serializable data class ItemList(val items: List<Item> = emptyList(), val total: Int = 0)
@Serializable data class CollectionItems(val collection: CollectionRef? = null, val items: List<Item> = emptyList())

@Immutable @Serializable
data class PersonImage(val itemId: Long = 0, val updatedAt: Long = 0, val index: Int = 0)

@Immutable @Serializable
data class SearchPerson(val name: String = "", val titles: Int = 0, val image: PersonImage? = null)

@Immutable @Serializable
data class SearchResult(
    val movies: List<Item> = emptyList(),
    val shows: List<Item> = emptyList(),
    val episodes: List<Item> = emptyList(),
    val people: List<SearchPerson> = emptyList(),
) {
    val isEmpty get() = movies.isEmpty() && shows.isEmpty() && episodes.isEmpty() && people.isEmpty()
}

@Immutable @Serializable
data class PersonTitles(val name: String = "", val image: PersonImage? = null, /** By item id. */ val roles: Map<String, String> = emptyMap(), val items: List<Item> = emptyList())

@Immutable @Serializable
data class User(val id: Long = 0, val name: String = "", val isAdmin: Boolean = false)

/** What the server offers. */
@Immutable @Serializable
data class ServerCaps(val transcode: Boolean = false, val maxTranscodeHeight: Int = 0, val liveTv: Boolean = false, val subtitleSearch: Boolean = false, val playOnTv: Boolean = false, /** It takes what was watched without it. */ val offline: Boolean = false)

@Serializable data class PublicInfo(val serverName: String = "", val version: String = "", val setupRequired: Boolean? = null)
@Serializable data class SignedIn(val token: String = "", val user: User = User(), val caps: ServerCaps = ServerCaps(), val prefs: JsonObject? = null)
@Immutable @Serializable data class Me(val user: User = User(), val prefs: JsonObject? = null, val serverName: String = "", /** Tells it from other servers at any address. Anyone can copy it, so it is no proof. */ val serverId: String = "", val version: String = "", val caps: ServerCaps = ServerCaps(), val key: String = "", val addresses: List<String> = emptyList())

@Immutable @Serializable
data class Device(val prefix: String = "", val client: String = "", val ip: String = "", val created: Long = 0, val lastSeen: Long = 0, val current: Boolean = false)
