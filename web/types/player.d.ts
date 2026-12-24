// player.js installs the methods of each player/*.js part onto
// Player.prototype at load time. This tells TypeScript about them.
import type { liveTv } from '../static/js/player/live-tv.js';
import type { preparation } from '../static/js/player/prepare.js';
import type { upNext } from '../static/js/player/up-next.js';
import type { skipSegments } from '../static/js/player/skip-segments.js';
import type { chapters } from '../static/js/player/chapters.js';
import type { trickplay } from '../static/js/player/trickplay.js';
import type { subtitles } from '../static/js/player/subtitles.js';
import type { audio } from '../static/js/player/audio.js';
import type { stats } from '../static/js/player/stats.js';
import type { menus } from '../static/js/player/menus.js';
import type { casting } from '../static/js/player/cast.js';
import type { toTv } from '../static/js/player/tv.js';
import type { Item, fileView, Plan, Segment } from './api.gen';

type Parts = typeof liveTv & typeof preparation & typeof upNext & typeof skipSegments & typeof chapters
  & typeof trickplay & typeof subtitles & typeof audio & typeof stats & typeof menus & typeof casting & typeof toTv;

declare module '../static/js/player.js' {
  interface Player extends Parts {
    // What the server sent for the title (GET /api/items/{id}) and its plan.
    item: Item;
    files: fileView[];
    file: fileView;
    segments: Segment[];
    plan: Plan | null;

    // State the parts keep on the player.
    menu: HTMLElement | null; // menus.js
    statsEl: HTMLElement | null; // stats.js
    trick: any; // trickplay.js: the sprite sheet layout
    trickTried: number; // trickplay.js
    subTrack: TextTrack | null; // subtitles.js
    upNextAt: number; // up-next.js
    cdTimer: ReturnType<typeof setInterval> | null; // up-next.js
    hlsOK: boolean | undefined; // cached nativeHls()
    // cast.js: the Cast session while the TV plays, its listener and message.
    casting: { session: any; device: string; player: any; ctl: any; loaded: boolean; start: number; paused: boolean; failed: Plan | null; onChange?: (e: any) => void } | null;
    offCast: (() => void) | undefined;
    castMsg: HTMLElement | null;
    castText: HTMLElement;
    // tv.js: the Play on TV button, or null, and the TV that is starting.
    tvBox: HTMLElement | null;
    tvBtn: HTMLButtonElement;
    tvMore: HTMLButtonElement;
    tvText: HTMLElement;
    moving: { tv: { id: string; name: string }; sent: boolean } | null;
  }
}
