import { writable, derived, get } from 'svelte/store';
import type { SessionRef } from '../lib/sessionRef';

export type PaneMode = 'shell' | 'claude' | 'claude-auto' | 'claude-yolo' | 'codex' | 'codex-auto' | 'gemini' | 'gemini-yolo';

/** What the host says a pane wants from the user (terminal:attention).
 *  Absent until the host sent one; a daemon from before never does. */
export interface PaneAttention {
  state: string;
  /** 0 permission, 1 question, 2 error, 3 done unseen, 4 working, 5 quiet. */
  rank: number;
  seen: boolean;
  detail: string;
  source: string;
  /** Unix seconds; 0 = unknown. */
  since: number;
}

export interface Pane {
  id: string;
  /** The backend's name for this pane's session; '' for a chat pane. */
  sessionId: SessionRef;
  name: string;
  mode: PaneMode;
  model: string;
  focused: boolean;
  /** 'sleeping' = pane was put to sleep on purpose (process tree killed, session
   *  object and scrollback alive); 'resuming' = claude is replaying the
   *  transcript after a wake-up (~12–15 s). Both are lifecycle states, not
   *  activity: they never contribute to a tab's unread badge. */
  activity: 'starting' | 'idle' | 'active' | 'done' | 'waitingPermission' | 'waitingAnswer' | 'error' | 'sleeping' | 'resuming';
  cost: string;
  running: boolean;
  maximized: boolean;
  issueNumber: number | null;
  issueTitle: string;
  issueBranch: string;
  worktreePath: string;
  branch: string;
  /** Merge-back target branch for a pane worktree (empty when not a worktree pane). */
  targetBranch: string;
  zoomDelta: number;
  background: boolean;
  display: 'terminal' | 'chat';
  conversationId: string;
  /** Claude session id pinned at launch (--session-id), used to resume on terminal⇄chat toggle. Empty for shell/codex/gemini. */
  claudeSessionId: string;
  /** MCP profile chosen at launch: '' = all globally registered servers,
   *  'none' = zero servers, otherwise a config.mcp_profiles name (issue #179). */
  mcpProfile: string;
  /** LLM-generated pane name (from the user's prompt). */
  autoName: string;
  /** The agent's own name for the session (Claude Code's session_name: the
   *  one set with /rename or --name, otherwise its generated title). */
  sessionName: string;
  /** OSC-derived window title from the PTY. */
  oscTitle: string;
  /** Which auto source was updated most recently — drives display (most-recent-wins). */
  autoNameSource: '' | 'llm' | 'osc';
  /** True once the user manually renamed the pane — suppresses all auto names. */
  userRenamed: boolean;
  /** Active worktree-finish flow phase. Independent of worktreePath/branch/
   *  targetBranch: those track "a worktree is active", this tracks "a finish
   *  run is in progress". Empty when no finish flow is active. */
  finishPhase: '' | 'preparing' | 'ready' | 'blocked' | 'merging' | 'cleanup';
  /** Unix seconds when the current activity state began; 0 = unknown. */
  activitySince: number;
  attention?: PaneAttention;
  /** Set while the pane was restored asleep and its process never ran. */
  dormant?: DormantPane;
}

/** What a never-started pane has to hand on unchanged if the app ends before
 *  anybody opens its tab. */
export interface DormantPane {
  /** claudeSessionId was pinned for this start: nothing to resume yet. */
  newConversation: boolean;
  /** The state before the restart and when it began (#189). */
  activity: string;
  activitySince: number;
}

/** Resolve the name shown in a pane titlebar.
 *  Priority: manual rename > the agent's own session name > most-recently-
 *  updated auto source > pane name. If the most-recent auto source happens to
 *  be empty, fall back to the other. */
export function paneDisplayName(pane: Pane): string {
  if (pane.userRenamed) return pane.name;
  if (pane.sessionName) return pane.sessionName;
  const recent = pane.autoNameSource === 'llm' ? pane.autoName
    : pane.autoNameSource === 'osc' ? pane.oscTitle
    : '';
  return recent || pane.autoName || pane.oscTitle || pane.name;
}

/** Native OS window title for the given active tab. Reflects the focused pane
 *  (so multi-window setups are distinguishable), falling back to the tab name.
 *  version is optional (appended so the running build stays visible in the
 *  title bar even once a tab/pane overwrites the initial main.go-set title). */
export function windowTitle(tab: Tab | null | undefined, version: string = '', blocking: number = 0): string {
  const base = (blocking > 0 ? `(${blocking}) ` : '') + (version ? `Multiterminal v${version}` : 'Multiterminal');
  if (!tab) return base;
  const focused = tab.panes.find((p) => p.id === tab.focusedPaneId);
  const ctx = focused ? paneDisplayName(focused) : tab.name;
  return ctx ? `${ctx} — ${base}` : base;
}

export interface Tab {
  id: string;
  name: string;
  dir: string;
  panes: Pane[];
  focusedPaneId: string;
  _highlight?: boolean;
  /** Relative column-width / row-height weights for the pane grid (resize
   *  handles). Applied only while their length matches the tab's current
   *  grid shape (see PaneGrid.svelte) — a mismatch (pane added/removed)
   *  falls back to equal fractions rather than a stale/misaligned layout. */
  colFractions?: number[];
  rowFractions?: number[];
}

/** Whether closing this tab should first ask for confirmation (it still has open panes). */
export function tabNeedsCloseConfirm(tab: Tab): boolean {
  return tab.panes.length > 0;
}

function createTabStore() {
  const { subscribe, update, set } = writable<{
    tabs: Tab[];
    activeTabId: string;
  }>({
    tabs: [],
    activeTabId: '',
  });

  let nextTabNum = 1;
  let nextPaneNum = 1;

  // Activity states arrive pre-confirmed: the backend holds a differing state
  // for debounceWindow before emitting it, so no smoothing is needed here.
  function applyActivity(sessionId: SessionRef, activity: string, cost: string, activitySince: number) {
    update((state) => {
      for (const tab of state.tabs) {
        for (const pane of tab.panes) {
          if (pane.sessionId === sessionId) {
            // A waking pane produces a burst of output while claude replays its
            // transcript (~12–15 s). Keeping "wacht auf" through that stretch
            // bridges the whole wake-up instead of flipping to "läuft" after a
            // second; any settled state (done/waiting/error) ends it.
            const stayResuming = pane.activity === 'resuming' && activity === 'active';
            // activitySince is paired with activity: while "resuming" is held,
            // the duration shown must still count from when it began, not from
            // the "active" state the backend confirmed underneath it.
            // Any state but "sleeping" means a process runs, whoever started it
            // (the tab, a queued prompt, another agent).
            if (activity && activity !== 'sleeping') delete pane.dormant;
            if (activity && !stayResuming) {
              pane.activity = activity as Pane['activity'];
              pane.activitySince = activitySince;
            }
            if (cost) pane.cost = cost;
            return state;
          }
        }
      }
      return state;
    });
  }

  return {
    subscribe,

    addTab(name?: string, dir?: string, setActive: boolean = true) {
      const id = `tab-${nextTabNum++}`;
      const tabName = name || `Tab ${nextTabNum - 1}`;
      update((state) => {
        state.tabs.push({
          id,
          name: tabName,
          dir: dir || '',
          panes: [],
          focusedPaneId: '',
        });
        if (setActive) state.activeTabId = id;
        return state;
      });
      return id;
    },

    closeTab(tabId: string) {
      update((state) => {
        if (state.tabs.length <= 1) return state;
        const idx = state.tabs.findIndex((t) => t.id === tabId);
        if (idx === -1) return state;
        state.tabs.splice(idx, 1);
        if (state.activeTabId === tabId) {
          state.activeTabId = state.tabs[Math.min(idx, state.tabs.length - 1)].id;
        }
        return state;
      });
    },

    setActiveTab(tabId: string) {
      update((state) => {
        state.activeTabId = tabId;
        return state;
      });
    },

    renameTab(tabId: string, name: string) {
      update((state) => {
        const tab = state.tabs.find((t) => t.id === tabId);
        if (tab) tab.name = name;
        return state;
      });
    },

    setTabDir(tabId: string, dir: string) {
      update((state) => {
        const tab = state.tabs.find((t) => t.id === tabId);
        if (tab && tab.panes.length === 0) {
          tab.dir = dir;
        }
        return state;
      });
    },

    renamePane(tabId: string, paneId: string, name: string) {
      update((state) => {
        const tab = state.tabs.find((t) => t.id === tabId);
        if (!tab) return state;
        const pane = tab.panes.find((p) => p.id === paneId);
        if (pane) {
          pane.name = name;
          pane.userRenamed = true; // a manual rename wins over any auto name
        }
        return state;
      });
    },

    /** Apply an auto-generated name (by session id). Ignored once the user
     *  manually renamed the pane. The most recently applied source wins on
     *  display (see paneDisplayName). source 'llm' sets autoName, 'osc' sets oscTitle. */
    setAutoName(sessionId: SessionRef, value: string, source: 'llm' | 'osc') {
      update((state) => {
        for (const tab of state.tabs) {
          const pane = tab.panes.find((p) => p.sessionId === sessionId);
          if (!pane || pane.userRenamed) continue;
          if (source === 'llm') pane.autoName = value;
          else pane.oscTitle = value;
          pane.autoNameSource = source;
        }
        return state;
      });
    },

    /** The agent's own name for a session (by session id). Empty is ignored:
     *  a status line without the field does not mean the name is gone. */
    setSessionName(sessionId: SessionRef, name: string) {
      if (!name) return;
      update((state) => {
        for (const tab of state.tabs) {
          const pane = tab.panes.find((p) => p.sessionId === sessionId);
          if (pane) pane.sessionName = name;
        }
        return state;
      });
    },

    addPane(tabId: string, sessionId: SessionRef, name: string, mode: PaneMode, model: string, issueNumber?: number | null, issueTitle?: string, issueBranch?: string, worktreePath?: string, branch?: string, targetBranch?: string, background?: boolean, display: 'terminal' | 'chat' = 'terminal', conversationId = '', claudeSessionId = '', mcpProfile = ''): string {
      const paneId = `pane-${nextPaneNum++}`;
      update((state) => {
        const tab = state.tabs.find((t) => t.id === tabId);
        if (!tab) return state;
        // Unfocus all existing panes
        tab.panes.forEach((p) => (p.focused = false));
        tab.panes.push({
          id: paneId,
          sessionId,
          name,
          mode,
          model,
          focused: true,
          activity: 'starting',
          cost: '',
          running: true,
          maximized: false,
          issueNumber: issueNumber ?? null,
          issueTitle: issueTitle ?? '',
          issueBranch: issueBranch ?? '',
          worktreePath: worktreePath ?? '',
          branch: branch ?? issueBranch ?? '',
          targetBranch: targetBranch ?? '',
          zoomDelta: 0,
          background: background ?? false,
          display,
          conversationId,
          claudeSessionId,
          mcpProfile,
          autoName: '',
          sessionName: '',
          oscTitle: '',
          autoNameSource: '',
          userRenamed: false,
          finishPhase: '',
          activitySince: 0,
        });
        tab.focusedPaneId = paneId;
        return state;
      });
      return paneId;
    },

    /** Mark a restored pane as asleep and never started. */
    setDormant(tabId: string, paneId: string, dormant: DormantPane) {
      update((state) => {
        const pane = state.tabs.find((t) => t.id === tabId)?.panes.find((p) => p.id === paneId);
        if (pane) {
          pane.dormant = dormant;
          pane.activity = 'sleeping';
        }
        return state;
      });
    },

    closePane(tabId: string, paneId: string) {
      update((state) => {
        const tab = state.tabs.find((t) => t.id === tabId);
        if (!tab) return state;
        const idx = tab.panes.findIndex((p) => p.id === paneId);
        if (idx === -1) return state;
        tab.panes.splice(idx, 1);
        if (tab.focusedPaneId === paneId && tab.panes.length > 0) {
          const newIdx = Math.min(idx, tab.panes.length - 1);
          tab.panes.forEach((p) => (p.focused = false));
          tab.panes[newIdx].focused = true;
          tab.focusedPaneId = tab.panes[newIdx].id;
        }
        return state;
      });
    },

    focusPane(tabId: string, paneId: string) {
      update((state) => {
        const tab = state.tabs.find((t) => t.id === tabId);
        if (!tab) return state;
        tab.panes.forEach((p) => (p.focused = p.id === paneId));
        tab.focusedPaneId = paneId;
        return state;
      });
    },

    toggleMaximize(tabId: string, paneId: string) {
      update((state) => {
        const tab = state.tabs.find((t) => t.id === tabId);
        if (!tab) return state;
        const pane = tab.panes.find((p) => p.id === paneId);
        if (pane) pane.maximized = !pane.maximized;
        return state;
      });
    },

    setZoomDelta(tabId: string, paneId: string, delta: number) {
      update((state) => {
        const tab = state.tabs.find((t) => t.id === tabId);
        if (!tab) return state;
        const pane = tab.panes.find((p) => p.id === paneId);
        if (pane) pane.zoomDelta = delta;
        return state;
      });
    },

    setGridFractions(tabId: string, cols: number[] | undefined, rows: number[] | undefined) {
      update((state) => {
        const tab = state.tabs.find((t) => t.id === tabId);
        if (!tab) return state;
        tab.colFractions = cols;
        tab.rowFractions = rows;
        return state;
      });
    },

    updateActivity(sessionId: SessionRef, activity: string, cost: string, activitySince: number) {
      applyActivity(sessionId, activity, cost, activitySince);
    },

    applyAttention(sessionId: SessionRef, att: PaneAttention) {
      update((state) => {
        for (const tab of state.tabs) {
          const pane = tab.panes.find((p) => p.sessionId === sessionId);
          if (pane) {
            pane.attention = att;
            return state;
          }
        }
        return state;
      });
    },

    setWorktree(sessionId: SessionRef, path: string, branch: string, targetBranch: string) {
      update((state) => {
        for (const tab of state.tabs) {
          const pane = tab.panes.find((p) => p.sessionId === sessionId);
          if (pane) {
            pane.worktreePath = path;
            pane.branch = branch;
            pane.targetBranch = targetBranch;
          }
        }
        return state;
      });
    },

    setFinishPhase(sessionId: SessionRef, phase: string) {
      update((state) => {
        for (const tab of state.tabs) {
          const pane = tab.panes.find((p) => p.sessionId === sessionId);
          if (pane) {
            pane.finishPhase = phase as Pane['finishPhase'];
          }
        }
        return state;
      });
    },

    clearWorktree(sessionId: SessionRef) {
      update((state) => {
        for (const tab of state.tabs) {
          const pane = tab.panes.find((p) => p.sessionId === sessionId);
          if (pane) {
            pane.worktreePath = '';
            pane.branch = '';
            pane.targetBranch = '';
          }
        }
        return state;
      });
    },

    markExited(sessionId: SessionRef) {
      update((state) => {
        for (const tab of state.tabs) {
          for (const pane of tab.panes) {
            if (pane.sessionId === sessionId) {
              pane.running = false;
              return state;
            }
          }
        }
        return state;
      });
    },

    getActiveTab(): Tab | undefined {
      const state = get({ subscribe });
      return state.tabs.find((t) => t.id === state.activeTabId);
    },

    getState() {
      return get({ subscribe });
    },

    forceCloseTab(tabId: string) {
      update((state) => {
        const tabs = state.tabs.filter(t => t.id !== tabId);
        const activeTabId = state.activeTabId === tabId
          ? (tabs.length > 0 ? tabs[tabs.length - 1].id : '')
          : state.activeTabId;
        return { ...state, tabs, activeTabId };
      });
    },

    importTab(tab: Tab) {
      update((s) => ({
        ...s,
        tabs: [...s.tabs, { ...tab, _highlight: true }],
        activeTabId: tab.id,
      }));
      setTimeout(() => {
        update((s) => ({
          ...s,
          tabs: s.tabs.map((t) => (t.id === tab.id ? { ...t, _highlight: false } : t)),
        }));
      }, 2000);
    },
  };
}

export const tabStore = createTabStore();

export const activeTab = derived(tabStore, ($state) =>
  $state.tabs.find((t) => t.id === $state.activeTabId)
);

export const allTabs = derived(tabStore, ($state) => $state.tabs);
