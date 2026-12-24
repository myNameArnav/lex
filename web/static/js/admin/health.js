// healthLine says whether the server is coping. A busy drive is only a
// warning when plays wait for it: a download can keep one busy for hours.
export function healthLine(strains, waits = 0, playing = 0) {
  if (!strains.length) return { warn: false, text: 'Running normally' };
  const drives = strains.some((x) => x.drive);
  const text = strains.map((x) => (x.path ? `${x.path}: ${x.text}` : x.text));
  if (drives && waits) text.push(`${waits} ${waits === 1 ? 'stream' : 'streams'} waiting for it.`);
  else if (drives && playing) text.push('Playback isn’t waiting for it.');
  return { warn: waits > 0 || strains.some((x) => !x.drive), text: text.join(' ') };
}
