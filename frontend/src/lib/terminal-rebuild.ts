import type { Terminal } from '@xterm/xterm';

// Giving a hidden pane's terminal away and getting it back (issue #228).
//
// xterm.js keeps the whole scrollback in the WebView. A pane that stays hidden
// for long is disposed and, when shown again, built from the host's replay
// (hub.Replay): the state right before the oldest byte the host still has,
// then every byte since. Because xterm.js parses the program's own bytes, it
// ends up with the program's own modes.

/** How long a pane has to be hidden before its terminal is given away. */
export const RELEASE_DELAY_MS = 10 * 60_000;

/** How long a replay may take to arrive before the pane says so and offers a
 *  way out. It covers a request without an answer as well as an answer whose
 *  replay never comes. */
export const REBUILD_TIMEOUT_MS = 5000;

/** How long to wait before asking the host again by itself. */
export const REBUILD_RETRY_MS = 3000;

/** Output drawn at one terminal size (hub.ReplaySegment). */
export interface ReplaySegment { rows: number; cols: number; data: string }

/**
 * Replace a terminal's content by a replay. Resolves once the last byte is
 * parsed; before that the terminal's modes are not the program's.
 *
 * The program did all this long ago, so nothing in it may act again: its
 * clipboard writes are swallowed here, and the caller has to ignore onData
 * until this resolves, because xterm.js answers the queries in it.
 */
export async function playReplay(terminal: Terminal, segments: ReplaySegment[], decode: (b64: string) => Uint8Array): Promise<void> {
  // The handler registered last is asked first.
  const muted = terminal.parser.registerOscHandler(52, () => true);
  try {
    // Whatever is still queued belongs to the old content.
    await new Promise<void>((done) => terminal.write('', done));
    terminal.reset();
    for (const seg of segments) {
      if (seg.rows > 0 && seg.cols > 0) terminal.resize(seg.cols, seg.rows);
      // Always written, even when empty: the callback is what keeps the next
      // resize behind the bytes of this size.
      await new Promise<void>((done) => terminal.write(decode(seg.data || ''), done));
    }
  } finally {
    muted.dispose();
  }
}

type Input = () => void | Promise<unknown>;

/**
 * Keeps user input in the order it was made.
 *
 * Shut, it holds everything: until a replay is through, the terminal does not
 * know whether the program asked for bracketed paste, and a multi-line paste
 * sent in that moment runs line by line. Open, it lets input through one after
 * the other, and what comes while something is still on its way (a paste waits
 * for the clipboard) queues behind it. An Enter must not overtake the text it
 * is meant for.
 */
export class InputGate {
  private held: Input[] = [];
  private isShut = false;
  private draining = false;
  private passing = false;

  /** A replay is running; the terminal's modes are not the program's. */
  get shut(): boolean { return this.isShut; }

  /** New input has to queue. False for what an input of the queue sets off. */
  get closed(): boolean { return !this.passing && (this.isShut || this.draining); }

  close(): void { this.isShut = true; }

  /** Forget what waits. Held for long, it would surprise more than help. */
  discard(): void { this.held = []; }

  open(): void {
    this.isShut = false;
    void this.drain();
  }

  run(input: Input): void {
    this.held.push(input);
    void this.drain();
  }

  private async drain(): Promise<void> {
    if (this.draining) return;
    this.draining = true;
    while (!this.isShut && this.held.length > 0) {
      const input = this.held.shift()!;
      try {
        this.passing = true;
        const sent = input();
        this.passing = false;
        if (sent) await sent;
      } catch (err) {
        console.error('[InputGate] input failed:', err);
      } finally {
        this.passing = false;
      }
    }
    this.draining = false;
  }
}

const MODIFIERS = new Set(['Shift', 'Control', 'Alt', 'AltGraph', 'Meta', 'CapsLock', 'NumLock', 'ScrollLock']);

/**
 * Whether a key can go to the terminal while a replay runs.
 *
 * Text can: xterm.js turns it into the same characters in every mode, and only
 * xterm.js can put a dead key or an IME composition together. Everything else
 * (arrows, Enter, Ctrl+C) is encoded by the modes the replay is about to set,
 * so it has to be pressed again afterwards (repeatKey).
 */
export function isTextKey(e: KeyboardEvent): boolean {
  if (MODIFIERS.has(e.key) || e.key === 'Dead' || e.key === 'Process' || e.isComposing || e.keyCode === 229) return true;
  if (e.key.length !== 1) return false;
  const altGr = (e.ctrlKey && e.altKey) || e.getModifierState('AltGraph');
  return altGr || !(e.ctrlKey || e.altKey || e.metaKey);
}

/** The same key press again, for the terminal only. */
export function repeatKey(e: KeyboardEvent): KeyboardEvent {
  return new KeyboardEvent(e.type, {
    key: e.key, code: e.code, keyCode: e.keyCode, location: e.location, repeat: e.repeat,
    ctrlKey: e.ctrlKey, shiftKey: e.shiftKey, altKey: e.altKey, metaKey: e.metaKey,
    bubbles: false, cancelable: true,
  } as KeyboardEventInit);
}
