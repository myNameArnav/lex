// Saving the original file of a title, to watch without a connection.

import { toast } from './ui.js';
import { streamName } from './spoilers.js';

/** The address a file is saved from, under the name it gets. */
export const downloadURL = (it, file) => `/api/files/${file.id}/download/${encodeURIComponent(streamName(it, file.name))}`;

// downloadFile hands the file to the browser's own downloads. It asks first
// whether the server will send it: a refused download only says "failed".
export async function downloadFile(it, file) {
  const url = downloadURL(it, file);
  try {
    const r = await fetch(url, { method: 'HEAD' });
    if (!r.ok) throw new Error(r.status === 403 ? 'This file is over the limit for streaming away from home' : r.status === 404 ? 'The file is missing on the server' : 'Could not download this file');
  } catch (err) {
    toast(err instanceof TypeError ? 'Could not reach the server' : err.message, 'error');
    return;
  }
  const a = document.createElement('a');
  a.href = url;
  a.download = '';
  document.body.append(a);
  a.click();
  a.remove();
}
