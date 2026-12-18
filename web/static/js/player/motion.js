// Animation callbacks reflect the browser compositor. Power saving and
// adaptive refresh can make this different from the physical panel rate.
export function estimateHz(times) {
  // Measure eight intervals at a time to tolerate rounded timestamps.
  const spans = [];
  for (let i = 8; i < times.length; i += 8) spans.push(times[i] - times[i - 8]);
  if (spans.length < 9) return null;
  spans.sort((a, b) => a - b);
  const median = spans[Math.floor(spans.length / 2)];
  const stable = spans.filter(ms => Math.abs(ms - median) <= median * 0.04);
  if (stable.length < spans.length * 0.75) return null;
  const hz = 8000 * stable.length / stable.reduce((a, b) => a + b, 0);
  return hz >= 20 && hz <= 600 ? hz : null;
}

// Short bursts keep the estimate current when moving between displays.
export function watchRefresh(report) {
  let frame, timer, times;
  function sample(time) {
    times.push(time);
    if (times.length < 73) frame = requestAnimationFrame(sample);
    else {
      report(estimateHz(times));
      timer = setTimeout(start, 15000);
    }
  }
  function stop() {
    cancelAnimationFrame(frame);
    clearTimeout(timer);
  }
  function start() {
    stop();
    times = [];
    if (!document.hidden) frame = requestAnimationFrame(sample);
  }
  document.addEventListener('visibilitychange', start);
  start();
  return () => {
    stop();
    document.removeEventListener('visibilitychange', start);
  };
}

export function motionAdvice(fps, hz) {
  if (!(fps > 0 && hz > 0)) return null;
  const ratio = hz / fps, nearest = Math.round(ratio);
  // Timing noise can exceed the difference between 59.94 and 60 Hz.
  const close = n => Math.abs(ratio - n) <= ratio * 0.005;
  if (nearest && close(nearest)) {
    return { cadence: `≈${nearest}× (even)`, risk: 'Low', tip: 'Keep the current refresh rate.' };
  }
  const slow = ratio < 1;
  const cadence = slow ? 'Fewer refreshes than frames' : close(2.5) ? '3:2 pulldown' :
    Math.floor(ratio) + ' or ' + Math.ceil(ratio) + ' refreshes per frame';
  // Prefer common laptop modes and show nominal labels for fractional rates.
  const choices = [120, 60, 144, 48, 50, 72, 75, 90, 96, 100, 165, 180, 240]
    .filter(rate => Math.abs(rate - fps * Math.round(rate / fps)) <= rate * 0.0011)
    .slice(0, 3);
  const target = choices.length ? choices.join(' / ') + ' Hz' : 'a multiple of ' + (+fps.toFixed(3)) + ' fps';
  return { cadence, risk: slow ? 'High' : 'Possible', tip: `Try ${target} in display settings if available.` };
}
