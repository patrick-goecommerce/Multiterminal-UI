import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, cleanup, fireEvent } from '@testing-library/svelte';
import type { Terminal } from '@xterm/xterm';

// The real component with the real xterm.js; only the backend is played.
const h = vi.hoisted(() => ({
  handlers: new Map<string, (e: any) => void>(),
  terminals: [] as any[],
  clipboard: { text: '', read: null as null | (() => Promise<string>) },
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
  ClipboardGetText: () => h.clipboard.read?.() ?? Promise.resolve(h.clipboard.text),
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
import { RELEASE_DELAY_MS, REBUILD_RETRY_MS, REBUILD_TIMEOUT_MS } from '../lib/terminal-rebuild';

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
  h.clipboard.read = null;
  vi.clearAllMocks();
  h.api.CanRebuildSession.mockReset().mockResolvedValue(true);
  h.api.RebuildSession.mockReset().mockResolvedValue(true);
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

  /** Show the released pane; its replay has not arrived yet. */
  async function waitingPane() {
    const { r } = await hiddenPane();
    await r.rerender({ active: true } as any);
    await settle(50);
    h.api.WriteToSession.mockClear();
    return r;
  }
  const PROTECTED = '\x1b[200~rm eins\nrm zwei\n\x1b[201~';
  const copy = (s: string) => { h.clipboard.text = s; };
  const ctrlV = () => press({ key: 'v', ctrlKey: true, keyCode: 86 } as any);
  const enter = () => press({ key: 'Enter', keyCode: 13 } as any);

  it('sends a paste and the Enter after it in that order', async () => {
    await waitingPane();
    copy('rm eins\nrm zwei\n');
    ctrlV();
    enter();
    press({ key: 'x', keyCode: 88 } as any);
    copy('etwas anderes');                              // too late for that paste
    await settle();
    expect(sent()).toEqual([]);
    output('', [MODES + '\x1b[c\x1b[6n' + 'alt\r\n']); // old queries are not answered
    await settle();
    expect(sent()).toEqual([PROTECTED, '\r', 'x']);
  });

  it('keeps that order without a rebuild too, however slow the clipboard is', async () => {
    render(TerminalPane, { props: { pane: pane(), active: true, tabId: 't' } as any });
    await settle();
    output(MODES);
    await settle();
    h.api.WriteToSession.mockClear();
    let answer!: (s: string) => void;
    h.clipboard.read = () => new Promise<string>((r) => { answer = r; });
    ctrlV();
    enter();
    await settle();
    expect(sent()).toEqual([]);
    answer('rm eins\nrm zwei\n');
    await settle();
    expect(sent()).toEqual([PROTECTED, '\r']);
  });

  it('does not lock the pane when the clipboard never answers', async () => {
    render(TerminalPane, { props: { pane: pane(), active: true, tabId: 't' } as any });
    await settle();
    h.api.WriteToSession.mockClear();
    h.clipboard.read = () => new Promise<string>(() => {});
    ctrlV();
    enter();
    await settle(5000);
    expect(sent()).toEqual(['\r']);
  });

  it('waits for one write to arrive before the next', async () => {
    await waitingPane();
    let arrived!: () => void;
    h.api.WriteToSession.mockImplementationOnce(() => new Promise<void>((r) => { arrived = r; }));
    copy('rm eins\nrm zwei\n');
    ctrlV();
    enter();
    output('', [MODES]);
    await settle();
    expect(sent()).toEqual([PROTECTED]);
    enter();
    arrived();
    await settle();
    expect(sent()).toEqual([PROTECTED, '\r', '\r']);
  });

  it('encodes arrows by the mode the replay brings', async () => {
    await waitingPane();
    press({ key: 'ArrowUp', keyCode: 38 } as any);
    output('', [MODES + '\x1b[?1h']); // application cursor keys
    await settle();
    expect(sent()).toEqual(['\x1bOA']);
  });

  it('keeps umlauts, AltGr and accents typed while it waits', async () => {
    await waitingPane();
    press({ key: 'ä', keyCode: 222 } as any);
    // A dead key, then the letter: the browser delivers the result as input.
    press({ key: 'Dead', keyCode: 220 } as any);
    term().textarea!.dispatchEvent(new InputEvent('input', { data: 'ê', inputType: 'insertText', bubbles: true }));
    press({ key: 'ArrowLeft', keyCode: 37 } as any);
    output('', [MODES]);
    await settle();
    expect(sent()).toEqual(['ä', 'ê', '\x1b[D']);
  });

  const hint = (r: any) => r.container.querySelector('[role=status]')?.textContent;
  const alertBox = (r: any) => r.container.querySelector('[role=alert]') as HTMLElement | null;
  const button = (r: any, name: string) => [...alertBox(r)!.querySelectorAll('button')].find((b) => b.textContent === name)!;

  it('says at once that it waits, and stops saying it', async () => {
    const r = await waitingPane();
    expect(hint(r)).toBe('Verlauf wird geladen …');
    expect(alertBox(r)).toBeNull();
    output('', [MODES + 'alt\r\n']);
    await settle();
    expect(hint(r)).toBeUndefined();
  });

  it.each([
    ['the host accepts but the replay never comes', () => Promise.resolve(true)],
    ['the request gets no answer', () => new Promise(() => {})],
    ['the host refuses', () => Promise.resolve(false)],
    ['the daemon is gone', () => Promise.reject(new Error('weg'))],
  ])('offers a way out when %s', async (_name, answer) => {
    const { r } = await hiddenPane();
    h.api.RebuildSession.mockImplementation(answer as any);
    const events: any[] = [];
    r.component.$on('restart', (e: any) => events.push(['restart', e.detail.keepConversation]));
    r.component.$on('close', (e: any) => events.push(['close', e.detail.paneId]));
    await r.rerender({ active: true } as any);
    h.api.WriteToSession.mockClear();
    copy('rm eins\nrm zwei\n');
    ctrlV();
    enter();
    await settle(REBUILD_TIMEOUT_MS + 100);
    expect(alertBox(r)!.textContent).toContain('Die Sitzung antwortet nicht');
    await fireEvent.click(button(r, 'Neu starten'));
    await fireEvent.click(button(r, 'Schließen'));
    expect(events).toEqual([['restart', true], ['close', 'p1']]);

    // It keeps asking by itself, and by hand at once.
    const before = h.api.RebuildSession.mock.calls.length;
    await fireEvent.click(button(r, 'Erneut versuchen'));
    expect(h.api.RebuildSession.mock.calls.length).toBe(before + 1);
    await settle(REBUILD_TIMEOUT_MS + REBUILD_RETRY_MS + 500);
    expect(h.api.RebuildSession.mock.calls.length).toBeGreaterThan(before + 1);
    expect(alertBox(r)).not.toBeNull();
    ctrlV(); // the pane says that nothing gets through

    // However late the replay is, it counts; nothing old is sent then.
    output('', [MODES + 'alt\r\n']);
    await settle();
    expect(alertBox(r)).toBeNull();
    expect(text(term())).toBe('alt');
    expect(sent()).toEqual([]);
    ctrlV();
    enter();
    await settle();
    expect(sent()).toEqual([PROTECTED, '\r']);
  });

  it('takes a second replay whole, wherever the first one is', async () => {
    await waitingPane();
    output('eins\r\n', [MODES + 'alt\r\n']);
    output('zwei\r\n', [MODES + 'alt\r\neins\r\n']); // while the first is parsed
    await settle();
    expect(text(term())).toBe('alt\neins\nzwei');
    output('drei\r\n');
    output('vier\r\n', [MODES + 'alt\r\neins\r\nzwei\r\ndrei\r\n']); // and once it is through
    await settle();
    expect(text(term())).toBe('alt\neins\nzwei\ndrei\nvier');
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
