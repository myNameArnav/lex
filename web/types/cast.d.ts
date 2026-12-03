// The Google Cast Web Sender SDK (cast.js loads it from gstatic.com): its
// two globals, loosely typed. Only cast.js and player/cast.js use them.

declare global {
  // eslint-disable-next-line no-var
  var chrome: any;
  // eslint-disable-next-line no-var
  var cast: any;
}

export {};
