// Run from the repo root with npx tla@0.0.22 web/tests/offline-sync.tla.ts -noTE
// Known counterexample on 3cf8719: edit(1), send(), edit(1), acknowledge().
// The first POST clears the second edit without ever sending it.
// Models one sync loop, excluding account changes, permanent errors,
// online writes and server processing. Checks retention, not eventual delivery.

// One user, one title, one watchlist field. Edits 1 and 2 set opposite
// values. Zero means absent. Each IndexedDB transaction is atomic.
let latest = 0;
let pending = 0;
let pendingTime = 0;
let sent = 0;
let sentTime = 0;
// Independent expectation: which edit still needs an acknowledgement?
let owed = 0;

// offline-library.js: watchChange + enqueue. Date.now() may repeat.
export function edit(time: 1 | 2) {
  if (latest === 2 || time < pendingTime) return;
  latest += 1;
  pending = latest;
  pendingTime = time;
  owed = latest;
}

// offline-sync.js: sync snapshots the head before awaiting the POST.
export function send() {
  if (sent !== 0 || pending === 0) return;
  sent = pending;
  sentTime = pendingTime;
}

export function retryableFailure() {
  if (sent === 0) return;
  sent = 0;
}

export function acknowledge() {
  if (sent === 0) return;
  if (pendingTime === sentTime) pending = 0;
  if (owed === sent) owed = 0;
  sent = 0;
}

export function newerEditSurvives() {
  return owed === 0 || pending === owed;
}
