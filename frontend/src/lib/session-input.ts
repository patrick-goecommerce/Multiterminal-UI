import * as App from '../../wailsjs/go/backend/App';
import { encodeForPty } from './claude';
import type { SessionRef } from './sessionRef';

// The only way input gets from the frontend to a session (issue #237).
//
// Wails answers every binding call on a goroutine of its own, so two calls on
// their way at the same time arrive in any order: typed characters came out
// swapped. Here a session has at most one write on its way, and what is typed
// meanwhile waits for it.

interface Waiting { text: string; sent: () => void }

const queues = new Map<SessionRef, Waiting[]>();

/**
 * Send input to a session, after everything sent to it before.
 *
 * Resolves once the backend has taken it. A write that fails is logged and not
 * repeated, because the program may have got it; what comes after it still goes
 * out.
 */
export function sendToSession(sessionId: SessionRef, text: string): Promise<void> {
  return new Promise((sent) => {
    const queue = queues.get(sessionId);
    if (queue) {
      queue.push({ text, sent });
      return;
    }
    const started = [{ text, sent }];
    queues.set(sessionId, started);
    void drain(sessionId, started);
  });
}

async function drain(sessionId: SessionRef, queue: Waiting[]): Promise<void> {
  while (queue.length > 0) {
    const batch = queue.splice(0, joinable(queue));
    try {
      await App.WriteToSession(sessionId, encodeForPty(batch.map((w) => w.text).join('')));
    } catch (err) {
      console.error('[session-input] write failed:', err);
    }
    for (const w of batch) w.sent();
  }
  queues.delete(sessionId);
}

const CONTROL = /[\x00-\x1f\x7f-\x9f]/;
/** Backspace, and the arrows and their neighbours (Home, Del, PgUp, …). */
const MOVES = /^(\x7f|\x1b(O|\[(1;\d)?)[A-DHF]|\x1b\[\d{1,2}(;\d)?~)$/;

/**
 * How many entries at the head of the queue go out as one write.
 *
 * Text does, so that fast typing costs fewer calls. So do the repeats of a held
 * key, or the cursor would keep moving after it was let go. Everything else
 * stays a write of its own: a TUI reads "text\r" in one piece as pasted text
 * with a line break in it, and submits nothing.
 */
function joinable(queue: Waiting[]): number {
  const first = queue[0].text;
  const fits = MOVES.test(first) ? (s: string) => s === first
    : CONTROL.test(first) ? () => false
    : (s: string) => !CONTROL.test(s);
  let n = 1;
  while (n < queue.length && fits(queue[n].text)) n++;
  return n;
}
