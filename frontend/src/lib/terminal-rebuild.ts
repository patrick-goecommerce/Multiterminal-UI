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

/** How long to wait before asking the host for a replay again. */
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
  terminal.reset();
  try {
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

/**
 * Holds user input while a terminal is being rebuilt.
 *
 * Until the replay is through, the terminal does not know whether the program
 * asked for bracketed paste. A multi-line paste sent in that moment goes out
 * unprotected and runs line by line. So input waits its turn, in order.
 */
export class InputGate {
  private held: (() => void)[] | null = null;

  get closed(): boolean { return this.held !== null; }

  close(): void { this.held ??= []; }

  /** Forget what waits. Held for long, it would surprise more than help. */
  discard(): void { if (this.held) this.held = []; }

  open(): void {
    const held = this.held ?? [];
    this.held = null;
    for (const fn of held) fn();
  }

  run(fn: () => void): void {
    if (this.held) this.held.push(fn);
    else fn();
  }
}
