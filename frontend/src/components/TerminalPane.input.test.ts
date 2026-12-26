import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, cleanup } from '@testing-library/svelte';
import type { Terminal } from '@xterm/xterm';

// Keys typed into the real component with the real xterm.js, against a backend
// whose calls overtake each other (issue #237).
const h = vi.hoisted(() => ({
  handlers: new Map<string, (e: any) => void>(),
  terminals: [] as any[],
  api: {
    WriteToSession: vi.fn(),
    ResizeSession: vi.fn(() => Promise.resolve()),
    ResyncSession: vi.fn(() => Promise.resolve()),
    GetQueue: vi.fn(() => Promise.resolve([])),
    GetGitBranch: vi.fn(() => Promise.resolve('')),
  } as Record<string, any>,
}));
vi.mock('../../wailsjs/go/backend/App', () => h.api);
vi.mock('../../wailsjs/runtime/runtime', () => ({
  EventsOn: (name: string, fn: any) => { h.handlers.set(name, fn); return () => h.handlers.delete(name); },
  ClipboardGetText: () => Promise.resolve('eingefügt'),
  ClipboardSetText: () => Promise.resolve(true),
}));
vi.mock('../lib/terminal', async (orig) => {
  const real = await orig<typeof import('../lib/terminal')>();
  return { ...real, createTerminal: (...a: Parameters<typeof real.createTerminal>) => {
    const inst = real.createTerminal(...a);
    h.terminals.push(inst.terminal);
    return inst;
  } };
});

import TerminalPane from './TerminalPane.svelte';

const pane = {
  id: 'p1', sessionId: 'h1:1', name: 'x', mode: 'claude', model: '', focused: true, activity: 'done', cost: '', running: true,
  maximized: false, issueNumber: null, issueTitle: '', issueBranch: '', worktreePath: '', branch: '', targetBranch: '',
  zoomDelta: 0, background: false, display: 'terminal', conversationId: '', claudeSessionId: '', mcpProfile: '', autoName: '',
  sessionName: '', oscTitle: '', autoNameSource: '', userRenamed: false, finishPhase: '', activitySince: 0,
};
const b64 = (s: string) => btoa(String.fromCharCode(...new TextEncoder().encode(s)));
const output = (data: string) => h.handlers.get('terminal:output-batch')!({ data: [{ id: 'h1:1', data: b64(data) }] });
const term = () => h.terminals.at(-1) as Terminal;
const settle = (ms = 400) => vi.advanceTimersByTimeAsync(ms);
const press = (init: KeyboardEventInit & { keyCode?: number }) => {
  const e = new KeyboardEvent('keydown', { bubbles: true, cancelable: true, ...init });
  term().textarea!.dispatchEvent(e);
  return e;
};

let arrived = '';
beforeEach(async () => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'requestAnimationFrame', 'cancelAnimationFrame', 'performance', 'Date'] });
  h.terminals.length = 0;
  arrived = '';
  let seed = 7;
  h.api.WriteToSession.mockReset().mockImplementation((_ref: string, data: string) => new Promise<void>((done) => {
    seed = (seed * 1103515245 + 12345) % 2147483648;
    setTimeout(() => {
      arrived += new TextDecoder().decode(Uint8Array.from(atob(data), (c) => c.charCodeAt(0)));
      done();
    }, (seed / 2147483648) * 80);
  }));
  Object.defineProperty(document, 'fonts', { configurable: true, value: { ready: Promise.resolve(), check: () => true } });
  window.matchMedia ??= ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} })) as any;
  (globalThis as any).ResizeObserver ??= class { observe() {} disconnect() {} unobserve() {} };
  (globalThis as any).IntersectionObserver ??= class { observe() {} disconnect() {} unobserve() {} };
  render(TerminalPane, { props: { pane, active: true, tabId: 't' } as any });
  await settle();
  arrived = '';
});
afterEach(() => { cleanup(); vi.useRealTimers(); });

describe('typing into a pane', () => {
  it('delivers 1,000 keys in order while the pane draws output', async () => {
    const letters = 'thequickbrownfoxjumpsoverthelazydog0123456789äöüß€';
    let expected = '';
    for (let i = 0; i < 1000; i++) {
      const key = letters[i % letters.length];
      press({ key, keyCode: 65 } as any);
      expected += key;
      if (i % 25 === 0) output('\x1b[2J\x1b[H' + 'x'.repeat(500));
      await settle(5);
    }
    await settle(10_000);
    expect(arrived).toBe(expected);
  });

  it('delivers a paste, keys, Enter and a terminal reply in the order they were made', async () => {
    press({ key: 'a', keyCode: 65 } as any);
    press({ key: 'v', ctrlKey: true, keyCode: 86 } as any);
    press({ key: 'b', keyCode: 66 } as any);
    press({ key: 'Enter', keyCode: 13 } as any);
    await settle();
    output('\x1b[c'); // the program asks what terminal this is
    await settle();
    press({ key: 'c', keyCode: 67 } as any);
    await settle(1000);
    expect(arrived).toBe('aeingefügtb\r\x1b[?1;2cc');
  });
});

describe('Ctrl shortcuts with Caps Lock on', () => {
  it('pastes on Ctrl+V and sends no ^V', async () => {
    const e = press({ key: 'V', ctrlKey: true, keyCode: 86, modifierCapsLock: true } as any);
    await settle(1000);
    expect(e.defaultPrevented).toBe(true);
    expect(arrived).toBe('eingefügt');
  });

  it.each(['Z', 'N', 'T', 'W', 'B', 'F'])('keeps Ctrl+%s from the program', async (key) => {
    press({ key, ctrlKey: true, keyCode: key.charCodeAt(0), modifierCapsLock: true } as any);
    await settle(1000);
    expect(arrived).toBe('');
  });

  it('still sends the control characters the app does not use', async () => {
    press({ key: 'C', ctrlKey: true, keyCode: 67, modifierCapsLock: true } as any);
    press({ key: 'R', ctrlKey: true, keyCode: 82, modifierCapsLock: true } as any);
    await settle(1000);
    expect(arrived).toBe('\x03\x12');
  });
});
