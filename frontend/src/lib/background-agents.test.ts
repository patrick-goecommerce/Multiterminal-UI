import { describe, it, expect, vi, beforeEach } from 'vitest';
import { get } from 'svelte/store';
import { checkForNewCommit, type BackgroundAgentsConfig } from './background-agents';
import { tabStore, type PaneMode } from '../stores/tabs';
import { config } from '../stores/config';

const app = vi.hoisted(() => ({
  GetLastCommitHash: vi.fn(),
  GetLastCommitDiff: vi.fn().mockResolvedValue('diff'),
  CreateSession: vi.fn(),
  AddToQueue: vi.fn().mockResolvedValue(undefined),
  ResolveMCPProfile: vi.fn(async (_dir: string, name: string) => `/profiles/${name}.json`),
  WriteToSession: vi.fn(),
}));
vi.mock('../../wailsjs/go/backend/App', () => app);

const review: BackgroundAgentsConfig = {
  review_enabled: true, review_tool: 'claude', review_model: 'haiku',
  review_prompt: 'Review {diff}', test_command: '',
};
const cli = { claude: 'claude', codex: 'codex', gemini: 'gemini' };
const strictWith = (name: string) => ['--strict-mcp-config', '--mcp-config', `/profiles/${name}.json`];

let dirs = 0;
let sessions = 0;

/** A tab with the given panes; the last one added has the focus. */
function tabWith(...panes: [PaneMode, string][]) {
  const dir = `/repo-${++dirs}`;
  const tabId = tabStore.addTab('t', dir);
  for (const [mode, profile] of panes) {
    tabStore.addPane(tabId, `0:${++sessions}`, mode, mode, '', null, '', '', '', '', '', false, 'terminal', '', '', profile);
  }
  return { tabId, dir };
}

/** Run the trigger across one new commit and return the launched argv and pane. */
async function reviewCommit({ tabId, dir }: { tabId: string; dir: string }, cfg = review) {
  app.GetLastCommitHash.mockResolvedValueOnce('aaa').mockResolvedValueOnce('bbb');
  await checkForNewCommit(dir, cfg, cli, tabId);
  await checkForNewCommit(dir, cfg, cli, tabId);
  const pane = tabStore.getState().tabs.find((t) => t.id === tabId)!.panes.find((p) => p.background)!;
  return { argv: app.CreateSession.mock.calls[0][0] as string[], pane };
}

describe('background review — MCP profile (issue #207)', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    app.CreateSession.mockImplementation(async () => `0:${++sessions}`);
    config.update((c) => ({ ...c, default_mcp_profile: '' }));
  });

  it('takes the profile of the focused claude pane and remembers it on the pane', async () => {
    config.update((c) => ({ ...c, default_mcp_profile: 'Slim' }));
    const tab = tabWith(['claude', 'Web']);
    const { argv, pane } = await reviewCommit(tab);
    expect(argv).toEqual(['claude', '--model', 'haiku', ...strictWith('Web')]);
    expect(app.ResolveMCPProfile).toHaveBeenCalledWith(tab.dir, 'Web');
    expect(pane.mcpProfile).toBe('Web');
  });

  it('takes the default when the focused claude pane has no profile', async () => {
    config.update((c) => ({ ...c, default_mcp_profile: 'Slim' }));
    const { argv } = await reviewCommit(tabWith(['claude', '']));
    expect(argv.slice(3)).toEqual(strictWith('Slim'));
  });

  it('ignores panes that did not have the focus or are not claude', async () => {
    config.update((c) => ({ ...c, default_mcp_profile: 'none' }));
    const { argv } = await reviewCommit(tabWith(['claude', 'Web'], ['shell', '']));
    expect(argv.slice(3)).toEqual(['--strict-mcp-config']);
  });

  it('leaves the call unchanged when no profile is set', async () => {
    const { argv } = await reviewCommit(tabWith(['claude', '']));
    expect(argv).toEqual(['claude', '--model', 'haiku']);
  });

  it('passes no MCP flags to another CLI', async () => {
    config.update((c) => ({ ...c, default_mcp_profile: 'Slim' }));
    const { argv } = await reviewCommit(tabWith(['claude', 'Web']), { ...review, review_tool: 'codex' });
    expect(argv).toEqual(['codex', '--model', 'haiku']);
    expect(app.ResolveMCPProfile).not.toHaveBeenCalled();
  });
});
