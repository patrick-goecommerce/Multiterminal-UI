import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

const app = vi.hoisted(() => ({ WriteToSession: vi.fn() }));
vi.mock('../../wailsjs/go/backend/App', () => app);

import { sendToSession } from './session-input';

const decode = (b64: string) => new TextDecoder().decode(Uint8Array.from(atob(b64), (c) => c.charCodeAt(0)));
/** What was handed to the backend, one entry per call. */
const calls = (ref = 'h1:1') => app.WriteToSession.mock.calls.filter((c) => c[0] === ref).map((c) => decode(c[1]));

/** A backend whose calls each take a random time, like goroutines under load. */
function shuffledBackend(seed: number) {
  const arrived = new Map<string, string>();
  let running = 0;
  const seen = { maxRunning: 0 };
  const random = () => (seed = (seed * 1103515245 + 12345) % 2147483648) / 2147483648;
  app.WriteToSession.mockImplementation((ref: string, b64: string) => new Promise<void>((done) => {
    seen.maxRunning = Math.max(seen.maxRunning, ++running);
    setTimeout(() => {
      arrived.set(ref, (arrived.get(ref) ?? '') + decode(b64));
      running--;
      done();
    }, random() * 80);
  }));
  return { arrived, seen };
}

beforeEach(() => { vi.useFakeTimers(); app.WriteToSession.mockReset().mockResolvedValue(undefined); });
afterEach(() => { vi.useRealTimers(); });

const CHARS = 'abcdefghijklmnopqrstuvwxyz0123456789 äöüß€ê🚀\r\x7f'.match(/./gsu)!;
const typed = (n: number) => Array.from({ length: n }, (_, i) => CHARS[(i * 7 + (i >> 4)) % CHARS.length]);

describe('sendToSession', () => {
  it.each([0, 1, 5, 30, 100])('keeps 1,000 characters in order at %i ms per key', async (gap) => {
    const { arrived, seen } = shuffledBackend(42 + gap);
    const text = typed(1000);
    for (const c of text) {
      void sendToSession('h1:1', c);
      if (gap) await vi.advanceTimersByTimeAsync(gap);
    }
    await vi.advanceTimersByTimeAsync(200_000);
    expect(arrived.get('h1:1')).toBe(text.join(''));
    expect(seen.maxRunning).toBe(1);
  });

  it('sends the first key at once', () => {
    void sendToSession('h1:1', 'a');
    expect(calls()).toEqual(['a']);
  });

  /** Send all of it while the first write is still on its way. */
  async function behindAWrite(...texts: string[]) {
    let arrive!: () => void;
    app.WriteToSession.mockImplementationOnce(() => new Promise<void>((r) => { arrive = r; }));
    const sent = ['>', ...texts].map((s) => sendToSession('h1:1', s));
    expect(calls()).toEqual(['>']);
    arrive();
    await Promise.all(sent);
    return calls().slice(1);
  }

  it('joins the text that waits', async () => {
    expect(await behindAWrite('h', 'ä', 'l', 'l', 'o')).toEqual(['hällo']);
  });

  // A TUI reads "text\r" in one piece as pasted text with a line break in it.
  it('never joins Enter to anything', async () => {
    expect(await behindAWrite('j', 'a', '\r', '\r', 'x')).toEqual(['ja', '\r', '\r', 'x']);
  });

  it('keeps a paste, a control key and a terminal reply in one piece each', async () => {
    const paste = '\x1b[200~a\nb\x1b[201~';
    expect(await behindAWrite('x', paste, 'y', '\x03', '\x03', '\x1b[I', '\x1b[I'))
      .toEqual(['x', paste, 'y', '\x03', '\x03', '\x1b[I', '\x1b[I']);
  });

  // Otherwise a held key keeps moving after it was let go.
  it('joins the repeats of a held Backspace or arrow', async () => {
    expect(await behindAWrite('\x7f', '\x7f', '\x1b[D', '\x1b[D', '\x1b[C', '\x1bOA', '\x1bOA'))
      .toEqual(['\x7f\x7f', '\x1b[D\x1b[D', '\x1b[C', '\x1bOA\x1bOA']);
  });

  it('does not let one session wait for another', () => {
    app.WriteToSession.mockImplementation(() => new Promise(() => {})); // stuck for good
    void sendToSession('h1:8', 'a');
    void sendToSession('h1:9', 'b');
    expect(calls('h1:9')).toEqual(['b']);
  });

  it('goes on after a write that failed, without sending it twice', async () => {
    const log = vi.spyOn(console, 'error').mockImplementation(() => {});
    app.WriteToSession.mockRejectedValueOnce(new Error('weg'));
    await Promise.all([sendToSession('h1:1', 'a'), sendToSession('h1:1', 'b')]);
    expect(calls()).toEqual(['a', 'b']);
    expect(log).toHaveBeenCalledTimes(1);
    log.mockRestore();
  });
});
