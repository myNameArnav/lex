package io.github.mynamearnav.lex.player

import android.content.Context
import android.media.AudioFormat
import android.media.MediaCodecInfo.CodecProfileLevel
import android.media.MediaCodecList
import android.media.MediaFormat
import android.os.Build
import androidx.annotation.OptIn
import androidx.media3.common.AudioAttributes
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.audio.AudioCapabilities
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.util.concurrent.ConcurrentHashMap

/** What this phone or TV, and what it is plugged into, can play. In the words Lex plans with. */
@OptIn(UnstableApi::class)
class DeviceCaps(private val context: Context) {
    /** What a decoder can do doesn't change while the app runs, and a TV takes long to say. */
    private fun video(mime: String, width: Int, height: Int, profile: Int? = null): Boolean = known.getOrPut(Asked(mime, width, height, profile)) {
        runCatching {
            val format = MediaFormat.createVideoFormat(mime, width, height)
            if (profile != null) format.setInteger(MediaFormat.KEY_PROFILE, profile)
            decoders.findDecoderForFormat(format) != null
        }.getOrDefault(false)
    }

    /** Changes when headphones or a receiver are connected. */
    fun audio(): Set<String> {
        val out = runCatching { AudioCapabilities.getCapabilities(context, AudioAttributes.DEFAULT, null) }.getOrNull() ?: return audioDecoders
        return audioDecoders + PASSED_ON.filterValues(out::supportsEncoding).keys
    }

    /** @param width the picture's: a device may decode a format, but not in 4K */
    fun forLex(width: Int = 1920, height: Int = 1080): JsonObject {
        val w = maxOf(width, height).coerceAtLeast(16)
        val h = minOf(width, height).coerceAtLeast(16)
        fun can(mime: String, profile: Int? = null) = video(mime, w, h, profile)
        return buildJsonObject {
            // What can't play as it is comes as HLS, not in the pieces a browser wants.
            put("mse", false)
            put("direct", buildJsonObject { for (k in listOf("mp4", "mkv", "webm", "ts", "m2ts", "avi")) put(k, true) })
            put("nativeVideo", buildJsonObject {
                put("h264", can(MimeTypes.VIDEO_H264)); put("h264_10", can(MimeTypes.VIDEO_H264, CodecProfileLevel.AVCProfileHigh10))
                put("hevc", can(MimeTypes.VIDEO_H265)); put("hevc10", can(MimeTypes.VIDEO_H265, CodecProfileLevel.HEVCProfileMain10))
                put("av1", can(MimeTypes.VIDEO_AV1)); put("av1_10", Build.VERSION.SDK_INT >= 29 && can(MimeTypes.VIDEO_AV1, CodecProfileLevel.AV1ProfileMain10))
                put("vp9", can(MimeTypes.VIDEO_VP9)); put("vp9_10", can(MimeTypes.VIDEO_VP9, CodecProfileLevel.VP9Profile2))
                put("vp8", can(MimeTypes.VIDEO_VP8)); put("dv5", can(MimeTypes.VIDEO_DOLBY_VISION, CodecProfileLevel.DolbyVisionProfileDvheStn))
                put("mpeg4", can(MimeTypes.VIDEO_MP4V)); put("mpeg2video", can(MimeTypes.VIDEO_MPEG2))
            })
            put("nativeAudio", buildJsonObject { for (k in audio()) put(k, true) })
        }
    }

    private data class Asked(val mime: String, val width: Int, val height: Int, val profile: Int?)

    private companion object {
        val decoders by lazy { MediaCodecList(MediaCodecList.REGULAR_CODECS) }
        val known = ConcurrentHashMap<Asked, Boolean>()

        val audioDecoders by lazy {
            mapOf(
                "aac" to MimeTypes.AUDIO_AAC, "mp3" to MimeTypes.AUDIO_MPEG, "mp2" to MimeTypes.AUDIO_MPEG_L2, "opus" to MimeTypes.AUDIO_OPUS, "vorbis" to MimeTypes.AUDIO_VORBIS,
                "flac" to MimeTypes.AUDIO_FLAC, "alac" to MimeTypes.AUDIO_ALAC, "ac3" to MimeTypes.AUDIO_AC3, "eac3" to MimeTypes.AUDIO_E_AC3, "dts" to MimeTypes.AUDIO_DTS, "truehd" to MimeTypes.AUDIO_TRUEHD,
            ).filterValues { runCatching { decoders.findDecoderForFormat(MediaFormat.createAudioFormat(it, 48000, 2)) != null }.getOrDefault(false) }.keys + PCM
        }

        val PCM = setOf("pcm_s16le", "pcm_s24le", "pcm_s16be", "pcm_f32le")
        val PASSED_ON = mapOf("ac3" to AudioFormat.ENCODING_AC3, "eac3" to AudioFormat.ENCODING_E_AC3, "dts" to AudioFormat.ENCODING_DTS, "truehd" to AudioFormat.ENCODING_DOLBY_TRUEHD)
    }
}
