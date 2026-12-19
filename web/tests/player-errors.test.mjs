import assert from 'node:assert/strict';
import test from 'node:test';
import { explainError } from '../static/js/player/errors.js';

test('a Chrome decode error on a live channel reads as plain words and retry is not the main action', () => {
  const e = explainError('PipelineStatus::PIPELINE_ERROR_DECODE: VDA Error 4', { live: true, stream: true });
  assert.equal(e.title, 'This channel isn’t playing');
  assert.match(e.text, /couldn’t play its video/);
  assert.equal(e.retryHelps, false);
  assert.doesNotMatch(e.text, /PIPELINE/);
});

test('the server being unreachable says so, and retrying can help', () => {
  for (const [msg, status] of [['Service Unavailable', 503], ['Failed to fetch', 0], ['HTTP 502', 502]]) {
    const e = explainError(msg, { status });
    assert.equal(e.title, 'Can’t reach the server', msg);
    assert.equal(e.retryHelps, true);
  }
});

test('transcoding turned off offers no retry, and tells admins where to turn it on', () => {
  const msg = 'video must be transcoded (video codec hevc not supported) but transcoding is disabled';
  assert.equal(explainError(msg).noRetry, true);
  assert.match(explainError(msg, { admin: true }).text, /Settings › Transcoding/);
  assert.doesNotMatch(explainError(msg).text, /Settings/);
});

test('a live channel whose source refuses points elsewhere', () => {
  const e = explainError('The channel’s source didn’t answer (upstream 403 Forbidden)', { live: true, stream: true, status: 502 });
  assert.match(e.text, /source isn’t answering/);
  assert.equal(e.retryHelps, false);
});

test('unknown errors keep their own text', () => {
  assert.equal(explainError('No playable file for this item'), null);
});

test('an unreadable file offers no retry and drops the admin-logs hint', () => {
  const msg = "file can't be read (damaged or still downloading)";
  const e = explainError(msg, { status: 422 });
  assert.equal(e.noRetry, true);
  assert.match(e.text, /damaged or still downloading/);
  assert.doesNotMatch(e.text, /admin logs|Dashboard/);
  assert.match(explainError(`${msg}: Invalid data found when processing input`, { admin: true }).text, /Dashboard › Library/);
});
