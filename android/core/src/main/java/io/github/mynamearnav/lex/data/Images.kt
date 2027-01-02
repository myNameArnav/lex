package io.github.mynamearnav.lex.data

import java.io.File

/**
 * Paths of pictures. Coil gets the address and the sign-in added in App. Widths: 160, 240, 320, 480, 640, 960, 1280.
 * @param saved where a download keeps it, which then counts
 */
data class LexImage(val path: String, val saved: File? = null)

object Images {
    private fun of(id: Long, kind: String, version: Long, width: Int) = LexImage("/api/items/$id/image/$kind?w=$width&v=$version")

    /** 2:3. An episode has its season's. */
    fun poster(i: Item, width: Int = 320) = of(i.id, "poster", i.updatedAt, width)

    /** 16:9, without a still that could give an episode away. */
    fun backdrop(i: Item, width: Int = 1280) = of(i.id, "backdrop", i.updatedAt, width)

    /** 16:9. A still for an episode, the backdrop for the rest. */
    fun wide(i: Item, width: Int = 640) = of(i.id, if (i.isEpisode || i.isMovie) "thumb" else "backdrop", i.updatedAt, width)

    /** For an episode whose still is hidden: its show's backdrop. */
    fun safeWide(i: Item, width: Int = 640) = if (i.isEpisode && i.showId > 0) of(i.showId, "series", i.updatedAt, width) else wide(i, width)

    fun person(item: Item, index: Int, width: Int = 240) = LexImage("/api/items/${item.id}/cast/$index/image?w=$width&v=${item.updatedAt}")
    fun person(p: PersonImage, width: Int = 240) = LexImage("/api/items/${p.itemId}/cast/${p.index}/image?w=$width&v=${p.updatedAt}")
    fun extra(e: Extra, width: Int = 480) = LexImage("/api/files/${e.id}/thumb?w=$width")
}
