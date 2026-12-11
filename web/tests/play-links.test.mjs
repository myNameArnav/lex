import assert from 'node:assert/strict';
import test from 'node:test';
import { detectPlatform, playIntent } from '../static/js/play-links.js';

const video = 'https://lex.example/api/files/7/direct/Some%20Film%20(2020).mkv?d=abcd&e=1&s=ff';

test('detectPlatform', () => {
  assert.equal(detectPlatform('Mozilla/5.0 (Linux; Android 14; Pixel 7) Chrome/131 Mobile'), 'android');
  assert.equal(detectPlatform('Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)'), 'ios');
  assert.equal(detectPlatform('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Safari', 5), 'ios');
  assert.equal(detectPlatform('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Safari', 0), 'other');
  assert.equal(detectPlatform('Mozilla/5.0 (X11; Linux x86_64) Firefox/140'), 'other');
});

test('intent: any player (no package), signed URL kept, title and start in ms', () => {
  assert.equal(playIntent({ video, title: 'Some Film', start: 754.2 }),
    'intent://lex.example/api/files/7/direct/Some%20Film%20(2020).mkv?d=abcd&e=1&s=ff#Intent;scheme=https;action=android.intent.action.VIEW;type=video/*;S.title=Some%20Film;i.position=754200;end');
});

test('intent: no position from the start; plain http keeps its scheme', () => {
  const u = playIntent({ video: 'http://192.0.2.1:8420/api/files/1/direct/a.mkv?d=1&e=2&s=3' });
  assert.equal(u, 'intent://192.0.2.1:8420/api/files/1/direct/a.mkv?d=1&e=2&s=3#Intent;scheme=http;action=android.intent.action.VIEW;type=video/*;end');
  assert.ok(!u.includes('package='));
});
