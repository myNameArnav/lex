import { owner } from './offline-library.js';
import { reachable, reconnect } from './offline.js';

// Recovery never navigates an active app. Keep in-progress playback, edits
// and scroll positions intact even when a new worker takes control.
export function installRecovery(playing, toast) {
  const notice = document.createElement('aside');
  notice.className = 'connection-notice';
  notice.setAttribute('role', 'status');
  const text = document.createElement('span');
  const action = document.createElement('button');
  action.className = 'btn sm';
  action.type = 'button';
  const later = document.createElement('button');
  later.className = 'btn sm ghost';
  later.textContent = 'Later';
  let update = false, down = false;
  function render() {
    if (!down && !update) { notice.remove(); return; }
    text.textContent = down ? 'Reconnecting to Lex…' : 'A Lex update is ready';
    action.textContent = down ? 'Retry now' : 'Reload';
    notice.replaceChildren(text, action);
    if (!down) notice.append(later);
    else if (owner() && !playing()) {
      const link = document.createElement('a');
      link.className = 'btn sm ghost';
      link.href = '/offline.html' + location.hash;
      link.textContent = 'Saved titles';
      notice.append(link);
    }
    document.body.append(notice);
  }
  const monitor = reconnect(reachable, () => {
    down = false;
    render();
    window.dispatchEvent(new CustomEvent('lex:reconnected'));
  });
  const lost = () => {
    if (down) return;
    down = true;
    render();
    monitor.start();
  };
  window.addEventListener('lex:unreachable', lost);
  window.addEventListener('offline', lost);
  action.onclick = () => {
    if (down) monitor.retry();
    else if (playing()) toast('Close the player before reloading Lex.');
    else location.reload();
  };
  later.onclick = () => { update = false; render(); };

  if (!('serviceWorker' in navigator) || !window.isSecureContext) return;
  const worker = navigator.serviceWorker;
  let controlled = !!worker.controller;
  worker.addEventListener('controllerchange', () => {
    if (controlled) { update = true; render(); }
    controlled = true;
  });
  window.addEventListener('load', async () => {
    try {
      const registration = await worker.register('/sw.js');
      let checked = Date.now();
      document.addEventListener('visibilitychange', () => {
        if (!document.hidden && Date.now() - checked >= 3600000) {
          checked = Date.now();
          registration.update().catch(() => {});
        }
      });
    } catch {
      if (navigator.onLine) toast('Offline startup is unavailable in this browser.', 'error');
    }
  }, { once: true });
}
