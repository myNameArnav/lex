// Google Cast sender. Loads Google's Web Sender SDK on demand (Chrome on
// desktop and Android only: other browsers can't cast with it), tells
// listeners when a Cast device appears or a session starts or ends, and
// talks to Google's Default Media Receiver: Lex's page stays the remote and
// the TV plays what the server sends it (player/cast.js).

const SDK_URL = 'https://www.gstatic.com/cv/js/sender/v1/cast_sender.js?loadCastFramework=1';

/** @type {Promise<boolean> | null} */
let ready = null;
/** @type {Set<() => void>} */
const listeners = new Set();

// Chrome-family browsers in a secure context. Chrome on iOS is Safari
// underneath and has no Cast; Firefox has no window.chrome.
export function castCapable() {
  const ua = navigator.userAgent;
  return !!globalThis.isSecureContext && !!globalThis.chrome && !/\b(iPhone|iPad|iPod)\b|CriOS|FxiOS/.test(ua);
}

// loadCast loads the SDK once and resolves whether Cast can be used.
export function loadCast() {
  if (ready) return ready;
  if (!castCapable()) return (ready = Promise.resolve(false));
  ready = new Promise((resolve) => {
    /** @type {any} */ (window).__onGCastApiAvailable = (ok) => {
      if (!ok) { resolve(false); return; }
      try { init(); resolve(true); } catch (e) { console.warn('cast', e); resolve(false); }
    };
    const s = document.createElement('script');
    s.src = SDK_URL;
    s.async = true;
    s.onerror = () => resolve(false);
    document.head.appendChild(s);
  });
  return ready;
}

function init() {
  const ctx = context();
  ctx.setOptions({
    receiverApplicationId: chrome.cast.media.DEFAULT_MEDIA_RECEIVER_APP_ID,
    // A reload while the TV plays rejoins its session.
    autoJoinPolicy: chrome.cast.AutoJoinPolicy.ORIGIN_SCOPED,
  });
  const emit = () => { for (const fn of listeners) fn(); };
  ctx.addEventListener(cast.framework.CastContextEventType.CAST_STATE_CHANGED, emit);
  ctx.addEventListener(cast.framework.CastContextEventType.SESSION_STATE_CHANGED, emit);
}

/** @returns {any} */
export function context() { return cast.framework.CastContext.getInstance(); }

// onCastChange calls fn when devices come or go or a session starts or
// ends; it returns the unsubscribe function.
export function onCastChange(fn) {
  listeners.add(fn);
  return () => { listeners.delete(fn); };
}

// castState is NO_DEVICES_AVAILABLE, NOT_CONNECTED, CONNECTING or CONNECTED.
export function castState() { return context().getCastState(); }
