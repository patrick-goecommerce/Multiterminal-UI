import { describe, it, expect, vi, beforeEach } from 'vitest';

const api = vi.hoisted(() => {
  let next = 0;
  const ref = () => Promise.resolve(`h1:${++next}`);
  return {
    LoadTabs: vi.fn(), SaveTabs: vi.fn(),
    EnsureProjectWorktreeSetup: vi.fn(() => Promise.resolve()),
    CreateSession: vi.fn(ref), CreateSleepingSession: vi.fn(ref),
    ResumeSession: vi.fn(() => Promise.resolve()),
    IsSessionSuspended: vi.fn(() => Promise.resolve(true)),
    CloseSession: vi.fn((): Promise<void> => Promise.resolve()),
    WorktreeDirExists: vi.fn(() => Promise.resolve(true)),
    LinkSessionIssue: vi.fn(),
    ResolveMCPProfile: vi.fn(() => Promise.resolve('C:/mcp/slim.json')),
    SeedActivitySince: vi.fn(() => Promise.resolve()),
    ListLiveSessions: vi.fn((): Promise<any[]> => Promise.resolve([])),
    AttachSession: vi.fn(() => Promise.resolve(true)),
    ResendActivity: vi.fn(() => Promise.resolve()),
  };
});
vi.mock('../../wailsjs/go/backend/App', () => api);

import { restoreSession, saveSession, restartKeepingConversation } from './session';
import { tabStore } from '../stores/tabs';
import { config } from '../stores/config';

const pane = (n: string, extra: Record<string, unknown> = {}) => ({
  name: n, mode: 1, model: 'opus', issue_number: 0, issue_branch: '', zoom_delta: 0, display: 'terminal',
  conversation_id: '', claude_session_id: `uuid-${n}`, claude_session_new: false, mcp_profile: 'slim',
  user_renamed: false, worktree_path: '', worktree_branch: '', target_branch: '',
  activity_since: 1700000000, activity_state: 'done', session_id: 'old:1', auto_name: `auto-${n}`, agent_name: `agent-${n}`,
  ...extra,
});

/** Five tabs with two Claude panes each, the third one on screen. */
const fiveTabs = () => ({
  active_tab: 2,
  tabs: [0, 1, 2, 3, 4].map((t) => ({
    name: `tab${t}`, dir: `D:/repos/p${t}`, focus_idx: 0,
    panes: [pane(`${t}a`), pane(`${t}b`)], col_fractions: [2, 1], focus_order: [1, 0],
  })),
});

const flag = (cmd: string[], name: string) => cmd[cmd.indexOf(name) + 1];

beforeEach(() => {
  vi.clearAllMocks();
  for (const t of tabStore.getState().tabs) tabStore.forceCloseTab(t.id);
  config.update((c) => ({ ...c, lazy_restore: undefined }));
});

describe('restoreSession starts only the visible tab', () => {
  it('starts 2 of 10 panes, the others sleep with name, project and mode', async () => {
    api.LoadTabs.mockResolvedValue(fiveTabs());
    await restoreSession('claude');

    expect(api.CreateSession.mock.calls.map((c: any[]) => c[1])).toEqual(['D:/repos/p2', 'D:/repos/p2']);
    expect(api.CreateSleepingSession).toHaveBeenCalledTimes(8);
    expect(api.ResumeSession).not.toHaveBeenCalled();

    const { tabs, activeTabId } = tabStore.getState();
    expect(tabs.map((t) => t.panes.map((p) => p.activity))).toEqual([
      ['sleeping', 'sleeping'], ['sleeping', 'sleeping'], ['starting', 'starting'],
      ['sleeping', 'sleeping'], ['sleeping', 'sleeping'],
    ]);
    expect(tabs.find((t) => t.id === activeTabId)!.name).toBe('tab2');
    expect(tabs[4].panes[1]).toMatchObject({ name: '4b', mode: 'claude', model: 'opus' });
  });

  it('hands a sleeping pane the same command an immediate start gets', async () => {
    api.LoadTabs.mockResolvedValue(fiveTabs());
    await restoreSession('claude');
    const cmd = (api.CreateSleepingSession.mock.calls as any[][])[0][0] as string[];
    expect(flag(cmd, '--resume')).toBe('uuid-0a');
    expect(cmd.join(' ')).toContain('C:/mcp/slim.json');
  });

  it('starts everything when switched off', async () => {
    config.update((c) => ({ ...c, lazy_restore: false }));
    api.LoadTabs.mockResolvedValue(fiveTabs());
    await restoreSession('claude');
    expect(api.CreateSession).toHaveBeenCalledTimes(10);
    expect(api.CreateSleepingSession).not.toHaveBeenCalled();
  });
});

describe('quitting before a tab was ever opened', () => {
  it('saves every sleeping pane as it was loaded, restart after restart', async () => {
    const before = fiveTabs();
    Object.assign(before.tabs[0].panes[0], {
      worktree_path: 'D:/repos/p0/.claude/worktrees/x', worktree_branch: 'terminal/x', target_branch: 'main',
      issue_number: 7, issue_branch: 'issue/7', zoom_delta: 2,
    });
    // A pane whose conversation never began, and a shell.
    Object.assign(before.tabs[1].panes[0], { claude_session_new: true });
    Object.assign(before.tabs[1].panes[1], { mode: 0, claude_session_id: '' });

    let state: any = before;
    for (let restart = 0; restart < 3; restart++) {
      for (const t of tabStore.getState().tabs) tabStore.forceCloseTab(t.id);
      api.LoadTabs.mockResolvedValue(state);
      await restoreSession('claude');
      saveSession();
      state = api.SaveTabs.mock.calls.at(-1)![0];
    }

    const bare = (s: any) => ({
      ...s,
      tabs: s.tabs.map((t: any, i: number) => i === s.active_tab ? t.name : {
        name: t.name, dir: t.dir, focus_idx: t.focus_idx, col_fractions: t.col_fractions, focus_order: t.focus_order,
        // The session number is new with every restart; nothing else may be.
        panes: t.panes.map((p: any) => ({ ...p, session_id: '' })),
      }),
    });
    expect(bare(state)).toEqual(bare(before));
  });

  it('keeps a pinned id that never ran a new conversation until it runs', async () => {
    const s = fiveTabs();
    Object.assign(s.tabs[0].panes[0], { claude_session_id: '' });
    api.LoadTabs.mockResolvedValue(s);
    await restoreSession('claude');
    const first = (api.CreateSleepingSession.mock.calls as any[][])[0][0] as string[];
    const id = flag(first, '--session-id');
    expect(first).not.toContain('--resume');

    saveSession();
    const saved = api.SaveTabs.mock.calls.at(-1)![0];
    expect(saved.tabs[0].panes[0]).toMatchObject({ claude_session_id: id, claude_session_new: true });

    // Once a process runs there is something to resume.
    const p = tabStore.getState().tabs[0].panes[0];
    tabStore.updateActivity(p.sessionId, 'resuming', '', 5);
    saveSession();
    expect(api.SaveTabs.mock.calls.at(-1)![0].tabs[0].panes[0]).toMatchObject({ claude_session_id: id, claude_session_new: false });
  });
});

describe('with the session daemon', () => {
  const live = [{ id: 'h1:900', name: 'x', dir: 'D:/repos/p0', mode: 'claude', activity: 'idle', running: false, never_started: true }];

  it('finds a pane an earlier window left asleep and does not start a second one', async () => {
    const s = fiveTabs();
    s.tabs[0].panes[0].session_id = 'h1:900';
    api.LoadTabs.mockResolvedValue(s);
    api.ListLiveSessions.mockResolvedValue(live);
    await restoreSession('claude');
    const p = tabStore.getState().tabs[0].panes[0];
    expect(p).toMatchObject({ sessionId: 'h1:900', activity: 'sleeping', dormant: { activity: 'done', activitySince: 1700000000 } });
    expect(api.ResumeSession).not.toHaveBeenCalled();
  });

  it('starts it at once when the switch is off', async () => {
    config.update((c) => ({ ...c, lazy_restore: false }));
    const s = fiveTabs();
    s.tabs[0].panes[0].session_id = 'h1:900';
    api.LoadTabs.mockResolvedValue(s);
    api.ListLiveSessions.mockResolvedValue(live);
    await restoreSession('claude');
    expect(api.ResumeSession).toHaveBeenCalledWith('h1:900');
  });
});

// A daemon from before sleeping sessions ignores the wish and starts them.
it('shows a pane as running when the daemon started it all the same', async () => {
  api.IsSessionSuspended.mockResolvedValue(false);
  api.LoadTabs.mockResolvedValue(fiveTabs());
  await restoreSession('claude');
  api.IsSessionSuspended.mockResolvedValue(true);
  const p = tabStore.getState().tabs[0].panes[0];
  expect(p.activity).toBe('starting'); // not "sleeping", which drops the first keys
  expect(p.dormant).toBeUndefined();
});

describe('restartKeepingConversation', () => {
  async function restored() {
    const s = fiveTabs();
    Object.assign(s.tabs[2].panes[0], {
      worktree_path: 'D:/repos/p2/.claude/worktrees/x', worktree_branch: 'terminal/x', target_branch: 'main',
      issue_number: 7, issue_branch: 'issue/7', zoom_delta: 2, user_renamed: true,
    });
    api.LoadTabs.mockResolvedValue(s);
    await restoreSession('claude');
    vi.clearAllMocks();
    return tabStore.getState().tabs[2];
  }

  it('goes on with the conversation, in its worktree, and loses nothing the pane had', async () => {
    const tab = await restored();
    const old = { ...tab.panes[0] };
    const id = await restartKeepingConversation(tab.id, tab.dir, tab.panes[0], 'claude', 'codex', 'gemini');

    expect(api.CloseSession).toHaveBeenCalledWith(old.sessionId);
    const [argv, dir] = (api.CreateSession.mock.calls as any[][])[0];
    expect(flag(argv, '--resume')).toBe('uuid-2a');
    expect(argv.join(' ')).toContain('C:/mcp/slim.json');
    expect(dir).toBe('D:/repos/p2/.claude/worktrees/x');

    const panes = tabStore.getState().tabs[2].panes;
    expect(panes.map((p) => p.id)).not.toContain(old.id);
    const { id: _i, sessionId: _s, activity: _a, activitySince: _t, focused: _f, oscTitle: _o, autoNameSource: _n, ...kept } = old;
    expect(panes.find((p) => p.id === id)).toMatchObject(kept);
  });

  it('keeps the old pane when nothing could be started', async () => {
    const tab = await restored();
    api.CreateSession.mockResolvedValueOnce('');
    expect(await restartKeepingConversation(tab.id, tab.dir, tab.panes[0], 'claude', 'codex', 'gemini')).toBe('');
    expect(tabStore.getState().tabs[2].panes).toHaveLength(2);
  });

  it('does not wait forever for a session that never answers', async () => {
    const tab = await restored();
    vi.useFakeTimers();
    api.CloseSession.mockReturnValueOnce(new Promise<void>(() => {}));
    const done = restartKeepingConversation(tab.id, tab.dir, tab.panes[0], 'claude', 'codex', 'gemini');
    await vi.advanceTimersByTimeAsync(3500);
    vi.useRealTimers();
    expect(await done).not.toBe('');
  });
});
