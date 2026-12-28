package io.github.mynamearnav.lex.player

import androidx.media3.session.MediaSession
import androidx.media3.session.MediaSessionService

class PlaybackService : MediaSessionService() {
    override fun onGetSession(info: MediaSession.ControllerInfo): MediaSession? = null
}
