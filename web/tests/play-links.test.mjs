import assert from 'node:assert/strict';
import test from 'node:test';
import { detectPlatform, opensPocket, playIntent, linkNote, resumeHint, playerCommand } from '../static/js/play-links.js';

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

test('opensPocket: phones by default, a remembered choice wins', () => {
  const pixel = 'Mozilla/5.0 (Linux; Android 14; Pixel 7) AppleWebKit/537.36 Chrome/131 Mobile Safari/537.36';
  const iphone = 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Mobile/15E148';
  const tablet = 'Mozilla/5.0 (Linux; Android 14; SM-X710) AppleWebKit/537.36 Chrome/131 Safari/537.36';
  const desktop = 'Mozilla/5.0 (X11; Linux x86_64) Chrome/131 Safari/537.36';
  assert.equal(opensPocket(null, pixel), true);
  assert.equal(opensPocket(null, iphone), true);
  assert.equal(opensPocket(null, tablet), false);
  assert.equal(opensPocket(null, desktop), false);
  assert.equal(opensPocket('0', pixel), false);
  assert.equal(opensPocket('1', desktop), true);
});

test('linkNote: only Android starts at the resume point; shared and copied links say where you stopped', () => {
  assert.equal(linkNote('android', '1:02:03'), 'Pick audio and subtitles in the player. Lex saves where you stop.');
  assert.equal(linkNote('ios', '1:02:03'), 'Share it to a player app. It starts at 0:00 there: skip to 1:02:03, where you stopped. Lex saves where you stop.');
  assert.equal(linkNote('other', '12:34'), 'Paste it into any video player. It starts at 0:00 there: skip to 12:34, where you stopped. Lex saves where you stop.');
  assert.equal(linkNote('other'), 'Paste it into any video player. Lex saves where you stop.');
  assert.match(resumeHint('5:00'), /skip to 5:00/);
});

test('desktop resume commands keep the signed link in one shell argument', () => {
  assert.equal(playerCommand('mpv', video, 3723.9), "mpv --start=3723 '" + video + "'");
  assert.equal(playerCommand('VLC', video, 3723.9), "vlc --start-time=3723 '" + video + "'");
  const tricky = video.replace('Some', "O'Brien");
  assert.equal(playerCommand('mpv', tricky, 60), "mpv --start=60 '" + tricky.replace("'", '%27') + "'");
});
