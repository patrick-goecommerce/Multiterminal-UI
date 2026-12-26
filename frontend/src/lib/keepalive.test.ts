import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';

const api = vi.hoisted(() => ({
  GetFirstClaudeSessionID: vi.fn(),
  CreateSession: vi.fn(),
  GetGlobalLastActivityUnix: vi.fn(),
  NudgeSession: vi.fn(),
}));
vi.mock('../../wailsjs/go/backend/App', () => api);
vi.mock('./window', () => ({ isMainWindow: () => true }));

import { startKeepAliveLoop } from './keepalive';
import { tabStore } from '../stores/tabs';
import { config } from '../stores/config';
import { get } from 'svelte/store';

const panes = () => tabStore.getState().tabs.flatMap((t) => t.panes);

let stop: () => void = () => {};

beforeEach(() => {
  vi.useFakeTimers();
  vi.clearAllMocks();
  api.GetFirstClaudeSessionID.mockResolvedValue('');
  api.CreateSession.mockResolvedValue('h1:1');
  api.GetGlobalLastActivityUnix.mockResolvedValue(100);
  api.NudgeSession.mockResolvedValue(undefined);
  for (const t of tabStore.getState().tabs) tabStore.forceCloseTab(t.id);
  tabStore.addTab('Workspace', 'D:/repos/p');
});

afterEach(() => {
  stop();
  vi.useRealTimers();
});

describe('startKeepAliveLoop', () => {
  const off = [
    ['the built-in default', () => get(config).keep_alive],
    ['null', () => ({ enabled: null, interval_minutes: 60, message: 'Hi!' })],
    ['false', () => ({ enabled: false, interval_minutes: 60, message: 'Hi!' })],
  ] as const;
  it.each(off.flatMap(([name, cfg]) => [
    [name, 'no Claude pane', cfg, ''] as const,
    [name, 'a Claude pane', cfg, 'h1:7'] as const,
  ]))('opens no pane and sends nothing with %s and %s', async (_name, _pane, cfg, existing) => {
    api.GetFirstClaudeSessionID.mockResolvedValue(existing);
    stop = await startKeepAliveLoop(cfg(), 'claude');
    await vi.advanceTimersByTimeAsync(65_000);

    expect(api.CreateSession).not.toHaveBeenCalled();
    expect(api.NudgeSession).not.toHaveBeenCalled();
    expect(panes()).toHaveLength(0);
  });

  it('opens a pane and greets it when switched on', async () => {
    api.GetFirstClaudeSessionID.mockImplementation(async () => (panes().length ? 'h1:1' : ''));
    stop = await startKeepAliveLoop({ enabled: true, interval_minutes: 60, message: 'Hi!' }, 'claude');
    await vi.advanceTimersByTimeAsync(5_000);

    expect(panes()).toHaveLength(1);
    expect(api.NudgeSession).toHaveBeenCalledExactlyOnceWith('h1:1');
  });
});
