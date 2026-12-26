import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, cleanup } from '@testing-library/svelte';
import type { Terminal } from '@xterm/xterm';

// The real component with the real xterm.js; only the backend is played.
const h = vi.hoisted(() => ({
  handlers: new Map<string, (e: any) => void>(),
  terminals: [] as any[],
  clipboard: { text: '' },
  api: {
    WriteToSession: vi.fn(() => Promise.resolve()),
    ResizeSession: vi.fn(() => Promise.resolve()),
    ResyncSession: vi.fn(() => Promise.resolve()),
    ResumeSession: vi.fn(() => Promise.resolve()),
    CanRebuildSession: vi.fn(() => Promise.resolve(true)),
    RebuildSession: vi.fn(() => Promise.resolve(true)),
    GetQueue: vi.fn(() => Promise.resolve([])),
    GetGitBranch: vi.fn(() => Promise.resolve('')),
  } as Record<string, any>,
}));
vi.mock('../../wailsjs/go/backend/App', () => h.api);
vi.mock('../../wailsjs/runtime/runtime', () => ({
  EventsOn: (name: string, fn: any) => { h.handlers.set(name, fn); return () => h.handlers.delete(name); },
  ClipboardGetText: () => Promise.resolve(h.clipboard.text),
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
import { RELEASE_DELAY_MS, REBUILD_RETRY_MS } from '../lib/terminal-rebuild';

const b64 = (s: string) => btoa(String.fromCharCode(...new TextEncoder().encode(s)));
const pane = (extra = {}) => ({
  id: 'p1', sessionId: 'h1:1', name: 'x', mode: 'claude', model: '', focused: true, activity: 'done', cost: '', running: true,
  maximized: false, issueNumber: null, issueTitle: '', issueBranch: '', worktreePath: '', branch: '', targetBranch: '',
  zoomDelta: 0, background: false, display: 'terminal', conversationId: '', claudeSessionId: '', mcpProfile: '', autoName: '',
  sessionName: '', oscTitle: '', autoNameSource: '', userRenamed: false, finishPhase: '', activitySince: 0, ...extra,
});
const output = (data: string, rebuild?: string[]) => h.handlers.get('terminal:output-batch')!({
  data: [{ id: 'h1:1', data: b64(data), rebuild: rebuild?.map((d) => ({ rows: 24, cols: 80, data: b64(d) })) }],
});
const sent = () => h.api.WriteToSession.mock.calls.map((c: any[]) =>
  new TextDecoder().decode(Uint8Array.from(atob(c[1]), (x) => x.charCodeAt(0))));
const term = () => h.terminals.at(-1) as Terminal;
const text = (t: Terminal) => Array.from({ length: t.buffer.active.length }, (_, i) => t.buffer.active.getLine(i)!.translateToString(true)).join('\n').trim();
/** Let timers, promises and xterm.js's own write queue run. */
const settle = (ms = 400) => vi.advanceTimersByTimeAsync(ms);
const press = (init: KeyboardEventInit & { keyCode?: number }) =>
  term().textarea!.dispatchEvent(Object.assign(new KeyboardEvent('keydown', { bubbles: true, cancelable: true, ...init }), {}));
const paste = async (s: string) => { h.clipboard.text = s; press({ key: 'v', ctrlKey: true, keyCode: 86 } as any); await settle(); };

const MODES = '\x1b[?2004h\x1b[?1003h\x1b[?1006h';

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'requestAnimationFrame', 'cancelAnimationFrame', 'performance', 'Date'] });
  h.terminals.length = 0;
  vi.clearAllMocks();
  h.api.CanRebuildSession.mockResolvedValue(true);
  h.api.RebuildSession.mockResolvedValue(true);
  Object.defineProperty(document, 'fonts', { configurable: true, value: { ready: Promise.resolve(), check: () => true } });
  window.matchMedia ??= ((q: string) => ({ matches: false, media: q, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} })) as any;
  (globalThis as any).ResizeObserver ??= class { observe() {} disconnect() {} unobserve() {} };
  (globalThis as any).IntersectionObserver ??= class { observe() {} disconnect() {} unobserve() {} };
});
afterEach(() => { cleanup(); vi.useRealTimers(); });

/** Show a pane whose program set its modes, hide it past the limit. */
async function hiddenPane() {
  const r = render(TerminalPane, { props: { pane: pane(), active: true, tabId: 't' } as any });
  await settle();
  output(MODES + 'alt\r\n');
  await settle();
  const first = term();
  expect(first.modes.bracketedPasteMode).toBe(true);
  await r.rerender({ active: false } as any);
  await settle(RELEASE_DELAY_MS + 1000);
  return { r, first };
}

describe('TerminalPane — hidden for ten minutes', () => {
  it('gives the terminal away, not a moment earlier', async () => {
    const r = render(TerminalPane, { props: { pane: pane(), active: true, tabId: 't' } as any });
    await settle();
    const gone = vi.spyOn(term(), 'dispose');
    await r.rerender({ active: false } as any);
    await settle(RELEASE_DELAY_MS - 1000);
    expect(gone).not.toHaveBeenCalled();
    await settle(2000);
    expect(gone).toHaveBeenCalledTimes(1);
    expect(r.container.querySelector('.xterm')).toBeNull();
  });

  it('counts anew when the tab was shown in between', async () => {
    const r = render(TerminalPane, { props: { pane: pane(), active: true, tabId: 't' } as any });
    await settle();
    const gone = vi.spyOn(term(), 'dispose');
    for (let i = 0; i < 3; i++) {
      await r.rerender({ active: false } as any);
      await settle(RELEASE_DELAY_MS * 0.7);
      await r.rerender({ active: true } as any);
      await settle();
    }
    expect(gone).not.toHaveBeenCalled();
  });

  it('keeps it when the host cannot bring it back', async () => {
    h.api.CanRebuildSession.mockResolvedValue(false);
    const { r, first } = await hiddenPane();
    await r.rerender({ active: true } as any);
    await settle();
    expect(term()).toBe(first);
    expect(h.api.RebuildSession).not.toHaveBeenCalled();
  });

  it('shows what was printed meanwhile exactly once', async () => {
    const { r } = await hiddenPane();
    output('waehrenddessen\r\n');           // no terminal: dropped, the host has it
    await settle();
    await r.rerender({ active: true } as any);
    await settle();
    expect(h.api.RebuildSession).toHaveBeenCalledWith('h1:1');
    output('waehrenddessen, spaet\r\n');    // still from before the replay
    output('danach\r\n', [MODES + 'alt\r\nwaehrenddessen\r\nwaehrenddessen, spaet\r\n']);
    output('live\r\n');
    await settle();
    expect(text(term())).toBe('alt\nwaehrenddessen\nwaehrenddessen, spaet\ndanach\nlive');
  });

  it('runs nothing of a multi-line paste', async () => {
    const { r, first } = await hiddenPane();
    await r.rerender({ active: true } as any);
    await settle();
    expect(term()).not.toBe(first);
    output('', [MODES + 'alt\r\n']);
    await settle();
    h.api.WriteToSession.mockClear();
    await paste('rm eins\nrm zwei\n');
    expect(sent()).toEqual(['\x1b[200~rm eins\nrm zwei\n\x1b[201~']);
    expect((term() as any)._core.coreMouseService.activeProtocol).toBe('ANY');
  });

  it('holds a paste and keys made before the replay is through', async () => {
    const { r } = await hiddenPane();
    await r.rerender({ active: true } as any);
    await settle();
    h.api.WriteToSession.mockClear();
    await paste('rm eins\nrm zwei\n');
    press({ key: 'ArrowUp', keyCode: 38 } as any);
    await settle();
    expect(sent()).toEqual([]);
    output('', [MODES + '\x1b[c\x1b[6n' + 'alt\r\n']); // old queries are not answered
    await settle();
    expect(sent().sort()).toEqual(['\x1b[200~rm eins\nrm zwei\n\x1b[201~', '\x1b[A'].sort());
  });

  it('stays shut while the host cannot answer, and tries again', async () => {
    const { r } = await hiddenPane();
    h.api.RebuildSession.mockRejectedValueOnce(new Error('daemon weg')).mockResolvedValueOnce(false);
    h.clipboard.text = 'rm eins\nrm zwei\n';
    await r.rerender({ active: true } as any);
    h.api.WriteToSession.mockClear();
    press({ key: 'v', ctrlKey: true, keyCode: 86 } as any);
    await settle(REBUILD_RETRY_MS / 2);
    expect(text(term())).toContain('erneut');
    press({ key: 'v', ctrlKey: true, keyCode: 86 } as any);
    output('live, noch ohne Neuaufbau\r\n');
    await settle(REBUILD_RETRY_MS * 2);
    expect(h.api.RebuildSession).toHaveBeenCalledTimes(3);
    expect(sent()).toEqual([]); // neither unprotected nor much later
    output('', [MODES + 'alt\r\n']);
    await settle();
    expect(sent()).toEqual([]);
    expect(text(term())).toBe('alt');
    await paste('rm eins\nrm zwei\n');
    expect(sent()).toEqual(['\x1b[200~rm eins\nrm zwei\n\x1b[201~']);
  });

  it('stops asking once the pane is gone', async () => {
    const { r } = await hiddenPane();
    h.api.RebuildSession.mockResolvedValue(false);
    await r.rerender({ active: true } as any);
    await settle();
    r.unmount();
    h.api.RebuildSession.mockClear();
    await settle(REBUILD_RETRY_MS * 5);
    expect(h.api.RebuildSession).not.toHaveBeenCalled();
  });

  it('starts over from the host when a hidden backlog overflows', async () => {
    const r = render(TerminalPane, { props: { pane: pane(), active: false, tabId: 't' } as any });
    await settle();
    output(MODES);
    output('x'.repeat(100));
    const big = 'y'.repeat(60_000);
    for (let i = 0; i < 90; i++) output(big);
    await settle();
    expect(h.api.ResyncSession).not.toHaveBeenCalled();
    await r.rerender({ active: true } as any);
    await settle();
    output('', [MODES + 'Rest\r\n']);
    await settle();
    expect(text(term())).toBe('Rest');
    expect(term().modes.bracketedPasteMode).toBe(true);
  });
});

describe('TerminalPane — restored asleep', () => {
  const dormant = { newConversation: false, activity: 'done', activitySince: 1 };

  it('starts on the first look, once, with the real size first', async () => {
    const p = pane({ activity: 'sleeping', dormant });
    const r = render(TerminalPane, { props: { pane: p, active: false, tabId: 't' } as any });
    await settle(60_000);
    expect(h.api.ResumeSession).not.toHaveBeenCalled();
    await r.rerender({ active: true } as any);
    await settle();
    await r.rerender({ active: false } as any);
    await r.rerender({ active: true } as any);
    await settle();
    expect(h.api.ResumeSession.mock.calls).toEqual([['h1:1']]);
    expect(h.api.ResizeSession.mock.invocationCallOrder[0]).toBeLessThan(h.api.ResumeSession.mock.invocationCallOrder[0]);
  });

  it('leaves a pane alone that was put to sleep, not restored asleep', async () => {
    render(TerminalPane, { props: { pane: pane({ activity: 'sleeping' }), active: true, tabId: 't' } as any });
    await settle();
    expect(h.api.ResumeSession).not.toHaveBeenCalled();
  });
});
