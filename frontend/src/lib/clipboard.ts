import { ClipboardGetText, ClipboardSetText } from '../../wailsjs/runtime/runtime';
import { encodeForPty } from './claude';
import * as App from '../../wailsjs/go/backend/App';
import type { Terminal } from '@xterm/xterm';
import type { SessionRef } from './sessionRef';

/** Wrap text in bracketed paste sequences if the terminal has the mode enabled. */
function bracketForPaste(text: string, terminal: Terminal | null): string {
  // Neutralize any bracketed-paste markers embedded in the clipboard content.
  // If the pasted text itself contained ESC[201~ (common in logs, docs, or
  // ANSI dumps), the receiving app would think the paste ended early and run
  // the remainder as typed commands.
  const clean = text.replace(/\x1b\[20[01]~/g, '');
  if (terminal && terminal.modes?.bracketedPasteMode) {
    return `\x1b[200~${clean}\x1b[201~`;
  }
  return clean;
}

/** Write text to the system clipboard, returning whether it ACTUALLY succeeded.
 *  Prefers the WebView2-native async Clipboard API (reliable and awaitable) and
 *  falls back to the Wails runtime. Callers MUST check the result before
 *  reporting success: the old fire-and-forget `ClipboardSetText(x)` silently
 *  kept the previous clipboard content on failure while the UI still showed
 *  "kopiert!" — the exact bug this replaces. */
export async function writeClipboard(text: string): Promise<boolean> {
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch (err) {
    console.warn('[clipboard] navigator.clipboard.writeText failed, falling back to Wails:', err);
  }
  try {
    await ClipboardSetText(text);
    return true;
  } catch (err) {
    console.error('[clipboard] ClipboardSetText failed:', err);
    return false;
  }
}

/** How long a paste waits for the clipboard. Input made after it waits too. */
const CLIPBOARD_TIMEOUT_MS = 3000;

/** The clipboard's text as of now, '' if it cannot be read. */
export async function readClipboard(): Promise<string> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    return (await Promise.race([
      ClipboardGetText(),
      new Promise<never>((_, reject) => {
        timer = setTimeout(() => reject(new Error('clipboard did not answer')), CLIPBOARD_TIMEOUT_MS);
      }),
    ])) || '';
  } catch (err) {
    console.error('[clipboard] read failed:', err);
    return '';
  } finally {
    clearTimeout(timer);
  }
}

/** Write the clipboard to the given PTY session. Resolves once it is sent.
 *  clipboard is its text as read when the paste was asked for; the terminal's
 *  modes are looked at when it goes out. */
export async function pasteToSession(sessionId: SessionRef, terminal: Terminal | null = null, clipboard: Promise<string> = readClipboard()): Promise<void> {
  try {
    const text = await clipboard;
    if (text) await App.WriteToSession(sessionId, encodeForPty(bracketForPaste(text, terminal)));
  } catch (err) {
    console.error('[clipboard] paste failed:', err);
  }
}

/** Copy the current terminal selection to the clipboard. Returns whether the
 *  copy actually succeeded; the selection is cleared ONLY on success so a
 *  failed copy stays selected and can be retried. */
export async function copySelection(terminal: Terminal): Promise<boolean> {
  if (!terminal.hasSelection()) return false;
  const ok = await writeClipboard(terminal.getSelection());
  if (ok) terminal.clearSelection();
  return ok;
}

/** Encode and write arbitrary text to a PTY session. */
export function writeTextToSession(sessionId: SessionRef, text: string): Promise<void> {
  return App.WriteToSession(sessionId, encodeForPty(text));
}

/** Decode an OSC 52 handler payload ("<selection>;<base64-or-?>") into text.
 *  Returns null for clipboard queries ("?") and malformed/invalid payloads —
 *  callers must not write those back to the clipboard. */
export function decodeOsc52(data: string): string | null {
  const semi = data.indexOf(';');
  if (semi === -1) return null;
  const payload = data.slice(semi + 1);
  if (payload === '' || payload === '?') return null;
  try {
    const binary = atob(payload);
    const bytes = Uint8Array.from(binary, (c) => c.charCodeAt(0));
    return new TextDecoder('utf-8').decode(bytes);
  } catch {
    return null;
  }
}

/** Register an OSC 52 handler so clipboard writes issued by the process
 *  running inside the PTY (e.g. a CLI's own "copied N chars to clipboard"
 *  feature) actually reach the OS clipboard. xterm.js does not act on OSC 52
 *  out of the box, so without this the escape sequence is silently dropped:
 *  the PTY-side program reports success while nothing is ever copied. */
export function registerOsc52Handler(terminal: Terminal): { dispose(): void } {
  return terminal.parser.registerOscHandler(52, (data: string) => {
    const text = decodeOsc52(data);
    if (text !== null) void writeClipboard(text);
    return true;
  });
}
