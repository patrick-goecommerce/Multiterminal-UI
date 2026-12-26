<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import TabBar from './components/TabBar.svelte';
  import Toolbar from './components/Toolbar.svelte';
  import PaneGrid from './components/PaneGrid.svelte';
  import Footer from './components/Footer.svelte';
  import Sidebar from './components/Sidebar.svelte';
  import LaunchDialog from './components/LaunchDialog.svelte';
  import ProjectDialog from './components/ProjectDialog.svelte';
  import SettingsDialog from './components/SettingsDialog.svelte';
  import CommandPalette from './components/CommandPalette.svelte';
  import CrashDialog from './components/CrashDialog.svelte';
  import IssueDialog from './components/IssueDialog.svelte';
  import BranchConflictDialog from './components/BranchConflictDialog.svelte';
  import FilePreview from './components/FilePreview.svelte';
  import DashboardView from './components/DashboardView.svelte';
  import SetupDialog from './components/SetupDialog.svelte';
  import LeftNav from './components/LeftNav.svelte';
  import SkillPicker from './components/SkillPicker.svelte';
  import KanbanBoard from './components/KanbanBoard.svelte';
  import AskUserDialog from './components/AskUserDialog.svelte';
  import WorktreeFinishDialog from './components/WorktreeFinishDialog.svelte';
  import CloseTabConfirmDialog from './components/CloseTabConfirmDialog.svelte';
  import { get } from 'svelte/store';
  import { tabStore, activeTab, allTabs, windowTitle, paneDisplayName, tabNeedsCloseConfirm } from './stores/tabs';
  import { workspace } from './stores/workspace';
  import { kanban } from './stores/kanban';
  import { config } from './stores/config';
  import { applyTheme, applyAccentColor } from './stores/theme';
  import { initI18n, setLanguage, t, type Language } from './stores/i18n';
  import type { PaneMode } from './stores/tabs';
  import { buildClaudeArgv, getClaudeName, encodeForPty, genSessionId, modeToPermissionMode } from './lib/claude';
  import { getWindowId, isMainWindow, getInitialTabs, getInitialView } from './lib/window';
  import { createGlobalKeyHandler } from './lib/shortcuts';
  import { sendNotification } from './lib/notifications';
  import { installExternalLinkInterceptor } from './lib/external-links';
  import { restoreSession, saveSession, closePaneSession, closeTabWithSessions, restartKeepingConversation } from './lib/session';
  import { NO_SESSION, sessionNumber, type SessionRef } from './lib/sessionRef';
  import { startKeepAliveLoop } from './lib/keepalive';
  import { fetchBranch, fetchCommitAge, fetchConflicts, fetchIssueCount, fetchRepoURL } from './lib/git-polling';
  import { checkForNewCommit } from './lib/background-agents';
  import { buildIssuePrompt, setupIssueBranch, resolveBranchConflict } from './lib/launch';
  import { resolveMCPConfigPath } from './lib/mcp';
  import type { IssueContext } from './lib/launch';
  import * as App from '../wailsjs/go/backend/App';
  import { EventsOn, Window } from '../wailsjs/runtime/runtime';
  import { subscribeChatEvents } from './lib/chat-events';
  import { sendQuickAction } from './lib/quickActionQueue';
  import { tabForProject } from './lib/projectTabs';
  import { seenTargetOf } from './lib/seenTracker';
  import { seenTracker, markSessionSeen } from './lib/seen';
  import { settleRestored } from './lib/restoreSettle';
  import { applyBriefing, loadBriefings, briefings } from './stores/briefings';
  import { hasWarnings } from './lib/briefing';
  import { createTargetSync } from './lib/targetSync';
  import { layoutModeOf, floatingStillValid, type LayoutMode } from './lib/focusLayout';
  import { attentionList, shouldToast, ENTRY_LABEL } from './lib/attention';
  import { next as nextAttention, back as backFromAttention, jumpToSession } from './lib/attentionNav';
  import { floatingPane, focusOrders, placePane, slotIndexOf } from './stores/focusLayout';

  const MAX_PANES_PER_TAB = 10;

  /** Message of whatever a tab layer's boundary caught (may not be an Error). */
  function errorMessage(err: unknown): string {
    return err instanceof Error ? err.message : String(err);
  }

  const _windowId = getWindowId();
  const _isMain = isMainWindow();

  // Tab dir -> project root, as the backend resolved it. Keyed by dir rather
  // than by tab, so a tab whose dir changed is simply looked up again.
  const projectRoots: Record<string, string> = {};
  async function resolveProjectRoots(tabs: typeof $allTabs): Promise<Record<string, string>> {
    await Promise.all(tabs.filter((t) => t.dir && !(t.dir in projectRoots)).map(async (t) => {
      try { projectRoots[t.dir] = await App.ProjectRoot(t.dir); } catch { projectRoots[t.dir] = t.dir; }
    }));
    return projectRoots;
  }
  // TODO: use _initialTabs to populate secondary window tabs (pending implementation)
  const _initialTabs = getInitialTabs();
  const _initialView = getInitialView();

  // If opened with ?view=dashboard, switch to that view on load
  if (_initialView === 'dashboard') {
    workspace.setView('dashboard');
  }

  let showLaunchDialog = false;
  let showProjectDialog = false;
  let showSettingsDialog = false;
  let showCommandPalette = false;
  let showSidebar = false;
  let showCrashDialog = false;
  let showSetupDialog = false;
  let showIssueDialog = false;
  let showDashboard = false;
  let showSkillPicker = false;
  let skillPickerDir = '';
  let skillPickerMode: 'init' | 'edit' = 'init';
  let projectInitialized = false;
  let pendingCloseTabId = '';
  let activeSkillCount = 0;
  let showAskUser = false;
  let askUserSessionId: SessionRef = '';
  let askUserSessionName = '';
  let askUserQuestion = '';
  let askUserOptions: string[] = [];
  let previewFilePath = '';
  let finishDialog: {
    visible: boolean;
    sessionId: SessionRef;
    state: 'ready' | 'blocked' | 'staging';
    worktreePath: string;
    targetBranch: string;
    commits: string[];
    stat: string;
    untracked: string[];
    cleanupOnly: boolean;
    reason: string;
    files: { path: string; status: string; selected: boolean }[];
    commitMessage: string;
    rebaseConflict: boolean;
    cleanupFailed: boolean;
  } = {
    visible: false,
    sessionId: '',
    state: 'ready',
    worktreePath: '',
    targetBranch: '',
    commits: [],
    stat: '',
    untracked: [],
    cleanupOnly: false,
    reason: '',
    files: [],
    commitMessage: '',
    rebaseConflict: false,
    cleanupFailed: false,
  };
  let editIssueData: { number: number; title: string; body: string; labels: string[]; state: string } | null = null;
  let launchIssueContext: { number: number; title: string; body: string; labels: string[] } | null = null;
  let issueCount = 0;
  let sidebarView: 'explorer' | 'source-control' | 'issues' = 'explorer';
  let branch = '';
  let repoURL = '';
  let commitAgeMinutes = -1;
  let updateAvailable = false;
  let latestVersion = '';
  let downloadURL = '';
  let canApplyUpdate = false;
  let updateStatus: 'idle' | 'updating' | 'restarting' | 'error' = 'idle';
  let updateError = '';
  let appVersion = '';

  let conflictCount = 0;
  let conflictFiles: string[] = [];
  let conflictOperation = '';
  let prevConflictCount = 0;

  let showBranchConflict = false;
  let branchConflictData: {
    currentBranch: string;
    currentIssueNumber: number;
    targetIssueNumber: number;
    targetIssueTitle: string;
    dirtyWorkingTree: boolean;
  } | null = null;
  let pendingLaunch: {
    type: PaneMode;
    model: string;
    issueCtx: { number: number; title: string; body: string; labels: string[] };
    name: string;
    sessionDir: string;
    claudeSessionId: string;
    mcpProfile: string;
  } | null = null;

  let resolvedClaudePath = 'claude';
  let claudeDetected = true;
  let resolvedCodexPath = 'codex';
  let codexDetected = false;
  let resolvedGeminiPath = 'gemini';
  let geminiDetected = false;

  let branchInterval: ReturnType<typeof setInterval> | null = null;
  let commitAgeInterval: ReturnType<typeof setInterval> | null = null;
  let updateCheckInterval: ReturnType<typeof setInterval> | null = null;
  let storeUnsubscribe: (() => void) | null = null;
  let orderUnsubscribe: (() => void) | null = null;
  let targetSyncUnsubscribe: (() => void) | null = null;
  let keepAliveCleanup: (() => void) | null = null;
  let chatEventsCleanup: (() => void) | null = null;
  let linkInterceptorCleanup: (() => void) | null = null;

  const handleGlobalKeydown = createGlobalKeyHandler({
    onNewPane: () => { showLaunchDialog = true; },
    onNewTab: () => { showProjectDialog = true; },
    // While the floating window has the keyboard, Ctrl+W closes that window,
    // not the project behind it.
    onCloseTab: () => {
      if (floatHasKeyboard && get(floatingPane)) { floatingPane.set(null); return; }
      if ($activeTab) requestCloseTab($activeTab.id);
    },
    onToggleSidebar: () => workspace.toggleSidebar(),
    onOpenIssues: () => workspace.openSidebar('issues'),
    onToggleMaximize: () => {
      // The floating window is already the one thing in front; maximizing the
      // active tab's pane from there would act on a pane the user is not in.
      if (floatHasKeyboard && get(floatingPane)) return;
      const tab = $activeTab;
      if (tab?.focusedPaneId) tabStore.toggleMaximize(tab.id, tab.focusedPaneId);
    },
    onFocusPane: (idx) => {
      const tab = $activeTab;
      if (tab && idx < tab.panes.length) tabStore.focusPane(tab.id, tab.panes[idx].id);
    },
    canAddPane: () => ($activeTab?.panes.length ?? 0) < MAX_PANES_PER_TAB,
    onToggleDashboard: () => {
      if ($workspace.activeView === 'dashboard') workspace.setView('terminals');
      else workspace.setView('dashboard');
    },
    onOpenSkills: () => { if (projectInitialized) openSkillEditor(); },
    onNextWaiting: () => jumpToNextWaiting(),
    onBackFromWaiting: () => backFromAttention(),
  });

  onMount(async () => {
    // Every window (main and detached) routes external links to the OS default
    // browser — WebView2 would otherwise open them in a chrome-less popup.
    linkInterceptorCleanup = installExternalLinkInterceptor();

    // Secondary window: load config (theme), restore detached tab, set up merge-on-close
    if (!_isMain) {
      // Apply theme from config
      try {
        const cfg = await App.GetConfig();
        config.set(cfg);
        applyTheme(cfg.theme || 'konzept');
        if (cfg.terminal_color) applyAccentColor(cfg.terminal_color);
      } catch { applyTheme('konzept'); }

      // Restore the tab that was detached into this window
      try {
        const stateJSON = await App.GetDetachedTabState(_windowId);
        if (stateJSON) {
          const tab = JSON.parse(stateJSON);
          tabStore.importTab(tab);
        }
      } catch (e) {
        console.error('[secondary] GetDetachedTabState failed', e);
      }

      // Push tab state to backend on every change so WindowClosing hook can
      // emit window:tabs-merged reliably (no IPC race on close).
      let saveTabsTimer: ReturnType<typeof setTimeout> | null = null;
      allTabs.subscribe(tabs => {
        if (saveTabsTimer) clearTimeout(saveTabsTimer);
        saveTabsTimer = setTimeout(() => {
          App.SaveWindowTabs(_windowId, JSON.stringify({ tabs })).catch(() => {});
        }, 300);
      });
      return; // skip rest of onMount for secondary windows
    }

    try {
      const cfg = await App.GetConfig();
      config.set(cfg);
      applyTheme(cfg.theme || 'konzept');
      if (cfg.terminal_color) applyAccentColor(cfg.terminal_color);
      if (cfg.sidebar_pinned) { workspace.setSidebarPinned(true); workspace.openSidebar('explorer'); }
      await initI18n((cfg.language || 'de') as Language);
      if (!cfg.setup_done) showSetupDialog = true;
    } catch { applyTheme('konzept'); await initI18n('de'); }

    try {
      resolvedClaudePath = (await App.GetResolvedClaudePath()) || 'claude';
      claudeDetected = await App.IsClaudeDetected();
    } catch {
      resolvedClaudePath = 'claude';
      claudeDetected = false;
    }

    try {
      resolvedCodexPath = (await App.GetResolvedCodexPath()) || 'codex';
      codexDetected = await App.IsCodexDetected();
    } catch {
      resolvedCodexPath = 'codex';
      codexDetected = false;
    }

    try {
      resolvedGeminiPath = (await App.GetResolvedGeminiPath()) || 'gemini';
      geminiDetected = await App.IsGeminiDetected();
    } catch {
      resolvedGeminiPath = 'gemini';
      geminiDetected = false;
    }

    try {
      const health = await App.CheckHealth();
      if (health.crash_detected && !health.logging_enabled) showCrashDialog = true;
      // Listeners that failed to bind used to be logged and swallowed, so a
      // second instance silently lost notification focus and agent control.
      const bindWarnings = health.bind_warnings || [];
      if (bindWarnings.length > 0) {
        const details = bindWarnings
          .map(w => `• ${$t(`app.bindService.${w.service}`)}: ${w.detail}`)
          .join('\n');
        alert($t('app.bindWarning', { details }));
      }
    } catch {}

    try { appVersion = await App.GetAppVersion(); } catch { appVersion = ''; }

    // Fully opt-in: no automatic update check/network call unless the user
    // has enabled it in Settings (auto_update_check_minutes > 0).
    if (($config.auto_update_check_minutes ?? 0) > 0) {
      checkForUpdates();
      updateCheckInterval = setInterval(checkForUpdates, $config.auto_update_check_minutes * 60000);
    }

    const restored = await restoreSession(resolvedClaudePath, resolvedCodexPath, resolvedGeminiPath);
    if (!restored) {
      let workDir = '';
      try { workDir = await App.GetWorkingDir(); } catch {}
      tabStore.addTab('Workspace', workDir);
    }

    // A window opened later in daemon mode still shows the briefings that exist.
    loadBriefings(get(allTabs).flatMap((t) => t.panes.map((p) => p.sessionId)));

    // Reconcile pane-worktree finish markers left over from a previous run.
    const reconcileDir = $activeTab?.dir || '';
    if (reconcileDir) App.ReconcileFinishMarkers(reconcileDir).catch(() => {});

    // Start keep-alive loop (auto-start + periodic ping).
    // NOTE: restoreSession() awaits every App.CreateSession() call before
    // returning, so the backend's session-mode tracking (used by
    // GetFirstClaudeSessionID in startKeepAliveLoop) already reflects all
    // restored panes by the time this runs.
    if ($config.keep_alive) {
      keepAliveCleanup = await startKeepAliveLoop($config.keep_alive, resolvedClaudePath);
    }

    // Subscribe to backend chat:* streaming events
    chatEventsCleanup = subscribeChatEvents();

    // Listen for tabs merging back from secondary windows
    EventsOn('window:tabs-merged', (event: any) => {
      try {
        const incoming = JSON.parse(event.data?.tabState ?? '{}');
        if (Array.isArray(incoming?.tabs)) {
          for (const tab of incoming.tabs) {
            tabStore.importTab(tab);
          }
        }
      } catch (e) {
        console.error('[window:tabs-merged] parse error', e);
      }
    });

    EventsOn('terminal:attention', (event: any) => {
      const info = event.data; // AttentionInfo { id, state, rank, seen, detail, source, since }
      const tab = $allTabs.find((t) => t.panes.some((p) => p.sessionId === info.id));
      const pane = tab?.panes.find((p) => p.sessionId === info.id);
      const before = pane?.attention;
      const next = {
        state: info.state, rank: info.rank, seen: info.seen,
        detail: info.detail ?? '', source: info.source ?? '', since: info.since ?? 0,
      };
      tabStore.applyAttention(info.id, next);
      // A restored pane's first settled state is the transcript's last one:
      // no toast, and a finished one counts as seen at once. A failed restart
      // is handled like any other pane.
      const settle = settleRestored(info.id, next);
      if (settle.markSeen) markSessionSeen(info.id);
      const lookedAt = document.hasFocus() && lookedAtRef === info.id;
      if (settle.toast && tab && pane && shouldToast(before, next, lookedAt, windowStartedAt)) {
        App.SendPaneNotification(`${ENTRY_LABEL[next.rank]} · ${tab.name}`,
          `${paneDisplayName(pane)}${next.detail ? ': ' + next.detail : ''}`, info.id).catch(() => {});
      }
    });
    // The host's review briefing for a pane whose turn just ended.
    EventsOn('terminal:briefing', (event: any) => {
      if (event.data?.id) applyBriefing(event.data.id, event.data.briefing);
    });
    // A toast about one pane was clicked: the backend raised the window.
    EventsOn('mtui:focus-session', (event: any) => {
      if (event.data?.id) jumpToSession(event.data.id);
    });

    // Wails v3: event handlers receive a WailsEvent object; payload is in event.data
    EventsOn('terminal:activity', (event: any) => {
      const info = event.data; // ActivityInfo { id, activity, cost, activitySince, title }
      // The same state can arrive twice (the hook's early report, then the
      // confirmed one), so the notification below keys off the transition.
      const before = $allTabs.flatMap((t) => t.panes).find((p) => p.sessionId === info.id)?.activity;
      tabStore.updateActivity(info.id, info.activity, info.cost, info.activitySince ?? 0);
      if (info.title) tabStore.setAutoName(info.id, info.title, 'osc');
      if (info.sessionName) tabStore.setSessionName(info.id, info.sessionName);
      // Notify when an issue-linked agent finishes (only when window is focused,
      // because TerminalPane already sends a notification when unfocused)
      if (info.activity === 'done' && before !== 'done' && document.hasFocus()) {
        for (const tab of $allTabs) {
          const pane = tab.panes.find((p: any) => p.sessionId === info.id);
          if (pane?.issueNumber) {
            sendNotification($t('app.agentDone', { number: pane.issueNumber }), pane.issueTitle || pane.name);
            break;
          }
        }
      }
    });
    // Native EnterWorktree detection: Claude decided on its own to isolate
    // work; MTUI only tracks and displays it (spec 2026-07-03).
    EventsOn('worktree:detected', (event: any) => {
      const p = event.data ?? event;
      if (!ownsSession(p.id)) return;
      tabStore.setWorktree(p.id, p.worktreePath, p.worktreeBranch, p.targetBranch || '');
    });
    EventsOn('worktree:cleared', (event: any) => {
      const p = event.data ?? event;
      if (!ownsSession(p.id)) return;
      tabStore.clearWorktree(p.id);
    });
    EventsOn('worktree:path-blocked', (event: any) => {
      const p = event.data ?? event;
      if (!ownsSession(p.id)) return;
      sendNotification($t('app.worktreePathBlocked'), $t('app.worktreePathBlockedBody', { path: p.path }));
    });
    // Worktree finish flow: confirm overlay + phase tracking + pane relaunch.
    // Runs ALONGSIDE the detection listeners above (spec 2026-07-03 rev 2 §11.1):
    // detected/cleared track "worktree active"; these track "finish in progress".
    // Payloads are filtered to sessions owned by a pane of THIS window.
    EventsOn('worktree:finish-ready', (event: any) => {
      const p = event.data ?? event;
      if (!ownsSession(p.sessionId)) return;
      tabStore.setFinishPhase(p.sessionId, 'ready');
      finishDialog = {
        visible: true,
        sessionId: p.sessionId,
        state: 'ready',
        worktreePath: '',
        targetBranch: p.targetBranch || '',
        commits: p.commits || [],
        stat: p.stat || '',
        untracked: p.untracked || [],
        cleanupOnly: !!p.cleanupOnly,
        reason: '',
        files: [],
        commitMessage: '',
        rebaseConflict: false,
        cleanupFailed: false,
      };
    });
    EventsOn('worktree:finish-blocked', (event: any) => {
      const p = event.data ?? event;
      if (!ownsSession(p.sessionId)) return;
      tabStore.setFinishPhase(p.sessionId, p.phase || '');
      // A real block ('blocked') and a post-merge cleanup failure (phase
      // 'cleanup' + cleanupFailed) both surface the overlay. 'preparing' is an
      // informative phase update (prep still running), and '' means cancel/abort
      // (e.g. CancelWorktreeFinish) — neither should reopen the confirm dialog.
      if (p.phase === 'blocked' || p.cleanupFailed) {
        finishDialog = {
          ...finishDialog,
          visible: true,
          sessionId: p.sessionId,
          state: 'blocked',
          reason: p.reason || '',
          rebaseConflict: false,
          cleanupFailed: !!p.cleanupFailed,
        };
      }
    });
    EventsOn('worktree:finish-done', async (event: any) => {
      const p = event.data ?? event;
      if (!ownsSession(p.sessionId)) return;
      finishDialog = { ...finishDialog, visible: false };
      await relaunchPaneAfterFinish(p.sessionId, p.mainRoot, p.mode);
    });
    // Auto-generated pane name (LLM summary of the user's prompt)
    EventsOn('pane:autoname', (event: any) => {
      const info = event.data; // PaneNameEvent { id, name }
      if (info?.name) tabStore.setAutoName(info.id, info.name, 'llm');
    });
    // A session was created outside this window's UI: an agent delegated a task
    // through the local MCP server, or somebody ran `mt new` in a terminal.
    // Attach it as a visible pane so it is where the user looks for it. The
    // session may live in the daemon rather than in this process, so the
    // host's event is what we go by and not a call we made ourselves.
    //
    // Main window only: every window receives the event, and without this each
    // one would draw its own pane for the same session.
    EventsOn('mtui:session-spawned', async (event: any) => {
      const info = event.data; // SessionSpawnedEvent { id, tool, model, dir, name, origin, projectRoot }
      if (!info?.id || !isMainWindow()) return;
      // The pane goes to its own project's tab, never to whichever tab happens
      // to be open: there it would sit in the wrong project and never show up
      // as waiting elsewhere (spec Befund 2). No tab switch either way.
      const roots = await resolveProjectRoots(get(allTabs));
      let tab = tabForProject(get(allTabs), roots, info.projectRoot || info.dir);
      if (!tab) {
        // The project root is the tab's identity, so a second spawn for the
        // same project finds this tab instead of creating another.
        const newDir = info.projectRoot || info.dir;
        const dirName = String(newDir || '').replace(/\\/g, '/').split('/').pop() || 'Agent';
        const id = tabStore.addTab(dirName, newDir, !get(activeTab));
        projectRoots[newDir] = newDir;
        tab = get(allTabs).find((t) => t.id === id) ?? null;
      }
      if (!tab) return;
      const isActive = tab.id === get(activeTab)?.id;
      const prevFocus = tab.focusedPaneId;
      const paneId = tabStore.addPane(tab.id, info.id, info.name || info.tool, info.tool, info.model || '',
        null, '', '', '', '', '', false, 'terminal', '', '');
      // Focus layout: an agent's pane goes to the small column and leaves the
      // keyboard where it was, instead of taking the big left slot while the
      // user is typing somewhere else.
      if (layoutMode === 'focus') {
        placePane(tab.id, paneId, 2);
        if (isActive && prevFocus && tab.panes.some((p) => p.id === prevFocus)) tabStore.focusPane(tab.id, prevFocus);
      }
    });
    EventsOn('terminal:exit', (event: any) => {
      const id: SessionRef = event.data.id;
      tabStore.markExited(id);
    });
    EventsOn('terminal:error', (event: any) => {
      const id: SessionRef = event.data.id;
      const msg: string = event.data.message;
      console.error('[terminal:error]', id, msg);
      alert($t('app.terminalError', { id: String(sessionNumber(id)), msg }));
    });

    // Ask-User Bridging: show dialog when agent needs input
    EventsOn('ask_user:question', (event: any) => {
      const q = event.data || event;
      askUserSessionId = q.session_id || q.sessionId || '';
      askUserSessionName = q.session_name || q.sessionName || '';
      askUserQuestion = q.question || '';
      askUserOptions = q.options || [];
      showAskUser = true;
    });

    // Board events: reload kanban board when a task transitions
    EventsOn('board:task-transition', (_payload: any) => {
      const dir = get(activeTab)?.dir || '';
      if (dir) {
        import('../wailsjs/go/backend/App').then(({ GetBoardTasks }) => {
          GetBoardTasks(dir).then(tasks => {
            kanban.setTasks(tasks || []);
          }).catch(() => {});
        });
      }
    });

    let saveTimer: ReturnType<typeof setTimeout> | null = null;
    const scheduleSave = () => {
      if (saveTimer) clearTimeout(saveTimer);
      saveTimer = setTimeout(saveSession, 1000);
    };
    storeUnsubscribe = tabStore.subscribe(scheduleSave);
    // The focus layout's order is saved with the tabs (SavedTab.focus_order).
    orderUnsubscribe = focusOrders.subscribe(scheduleSave);
    // Merge targets go to the host so a briefing can compare against them.
    targetSyncUnsubscribe = allTabs.subscribe(createTargetSync(App.SetSessionTarget));

    window.addEventListener('beforeunload', saveSession);
    updateBranch();
    updateRepoURL();
    updateCommitAge();
    updateIssueCount();
    updateConflicts();
    // Each of these starts a git process (plus a console host on Windows).
    // A minimised or hidden window shows none of the results, so it skips
    // them; the next tick after it comes back catches up.
    branchInterval = setInterval(() => {
      if (document.hidden) return;
      updateBranch();
      updateConflicts();
    }, 10000);
    commitAgeInterval = setInterval(() => {
      if (!document.hidden) updateCommitAge();
    }, 30000);
    document.addEventListener('keydown', handleGlobalKeydown);
    document.addEventListener('focusin', trackKeyboardOwner);
  });

  onDestroy(() => {
    if (branchInterval) clearInterval(branchInterval);
    if (commitAgeInterval) clearInterval(commitAgeInterval);
    if (updateCheckInterval) clearInterval(updateCheckInterval);
    if (storeUnsubscribe) storeUnsubscribe();
    if (orderUnsubscribe) orderUnsubscribe();
    if (targetSyncUnsubscribe) targetSyncUnsubscribe();
    if (keepAliveCleanup) keepAliveCleanup();
    if (chatEventsCleanup) chatEventsCleanup();
    if (linkInterceptorCleanup) linkInterceptorCleanup();
    window.removeEventListener('beforeunload', saveSession);
    document.removeEventListener('keydown', handleGlobalKeydown);
    document.removeEventListener('focusin', trackKeyboardOwner);
  });

  async function updateBranch() {
    const tab = $activeTab;
    if (!tab) return;
    branch = await fetchBranch(tab.dir || '.');
  }

  async function updateRepoURL() {
    const tab = $activeTab;
    repoURL = tab ? await fetchRepoURL(tab.dir || '') : '';
  }

  // Refresh per-tab git/issue/worktree state only when the ACTIVE TAB actually
  // changes (id or dir), NOT on every tabStore mutation. The derived $activeTab
  // re-emits on every scan-driven activity/cost update (many times per second),
  // and the old inline block re-ran all of these each time — updateIssueCount()
  // spawns a `gh` process per call, which produced a runaway spawn storm
  // (hundreds/sec across tabs) that could exhaust the process and crash the app.
  // Periodic refresh for branch/conflicts/commitAge is already handled by the
  // interval timers in onMount; this block is purely the on-tab-switch refresh.
  let lastActiveTabKey = '';
  $: if ($activeTab) pollActiveTab($activeTab);

  function pollActiveTab(tab: { id: string; dir: string }) {
    const key = `${tab.id}\0${tab.dir}`;
    if (key === lastActiveTabKey) return;
    lastActiveTabKey = key;
    updateBranch();
    updateRepoURL();
    updateCommitAge();
    updateIssueCount();
    updateConflicts();
    checkProjectInit(tab.dir);
  }

  async function updateCommitAge() {
    const tab = $activeTab;
    if (!tab) return;
    const dir = tab.dir || '.';
    commitAgeMinutes = await fetchCommitAge(dir);
    const bg = $config.background_agents;
    if (bg?.review_enabled || bg?.test_enabled) {
      checkForNewCommit(dir, bg, { claude: resolvedClaudePath, codex: resolvedCodexPath, gemini: resolvedGeminiPath }, tab.id);
    }
  }

  async function updateConflicts() {
    const tab = $activeTab;
    const info = await fetchConflicts(tab?.dir || '');
    if (prevConflictCount === 0 && info.count > 0) {
      const opLabel = info.operation
        ? ` (${info.operation.charAt(0).toUpperCase() + info.operation.slice(1)})`
        : '';
      sendNotification(
        $t('app.mergeConflicts', { op: opLabel }),
        $t('app.conflictFiles', { count: info.count })
      );
    }
    prevConflictCount = info.count;
    conflictCount = info.count;
    conflictFiles = info.files;
    conflictOperation = info.operation;
  }

  // Shared by the periodic background check below and by SettingsDialog's
  // manual "Jetzt nach Updates suchen" button (via the updateChecked event) —
  // both need to feed the same App-level state that drives the footer's
  // apply-update button, not just show a message locally.
  function applyUpdateInfo(info: { updateAvailable: boolean; latestVersion: string; downloadURL: string; assetURL?: string; checksumURL?: string }) {
    updateAvailable = info.updateAvailable;
    latestVersion = info.latestVersion;
    downloadURL = info.downloadURL;
    canApplyUpdate = !!(info.assetURL && info.checksumURL);
    if (updateAvailable) updateStatus = 'idle';
  }

  async function checkForUpdates() {
    try {
      applyUpdateInfo(await App.CheckForUpdates());
    } catch {
      // best-effort background check — ignore errors (network, rate-limit, etc.)
    }
  }

  async function applyUpdate() {
    updateStatus = 'updating';
    updateError = '';
    try {
      await App.ApplyUpdate();
      // Success: the backend is about to exit and relaunch itself.
      updateStatus = 'restarting';
    } catch (err) {
      updateStatus = 'error';
      updateError = err instanceof Error ? err.message : String(err);
    }
  }

  async function handleLaunch(e: CustomEvent<{ type: PaneMode; model: string; issue?: { number: number; title: string; body: string; labels: string[] } | null; display?: 'terminal' | 'chat'; permissionMode?: string; mcpProfile?: string }>) {
    const { type, model, issue, display = 'terminal', permissionMode = 'plan', mcpProfile = '' } = e.detail;
    showLaunchDialog = false;
    const issueCtx = issue || launchIssueContext;
    launchIssueContext = null;
    const tab = $activeTab;
    if (!tab) return;
    if (tab.panes.length >= MAX_PANES_PER_TAB) {
      alert($t('app.maxPanes', { max: MAX_PANES_PER_TAB }));
      return;
    }

    if (display === 'chat') {
      const provider = type.startsWith('codex') ? 'codex' : type.startsWith('gemini') ? 'gemini' : 'claude';
      try {
        const conv = await App.CreateConversation(provider, model || '', tab.dir || '', permissionMode, '', mcpProfile);
        const name = getClaudeName(type, model);
        // Chat panes have no argv, but the profile rides along so toggling the
        // pane back to terminal keeps the user's MCP choice.
        tabStore.addPane(tab.id, NO_SESSION, name, type, model || '', null, '', '', '', '', '', false, 'chat', conv.id, '', mcpProfile);
        workspace.setView('terminals');
      } catch (err) { console.error('[handleLaunch] CreateConversation failed:', err); }
      return;
    }

    // Pin a session id for claude panes so they can be resumed when toggled to
    // chat display (and vice versa). Empty for shell/codex/gemini.
    const claudeSessionId = type.startsWith('claude') ? genSessionId() : '';
    const baseName = getClaudeName(type, model);
    const name = issueCtx ? `${baseName} – #${issueCtx.number}` : baseName;
    try {
      let issueBranch = '';
      let worktreePath = '';
      let targetBranch = '';
      let sessionDir = tab.dir || '';

      if (issueCtx) {
        const result = await setupIssueBranch(
          sessionDir, issueCtx,
          $config.auto_branch_on_issue !== false,
        );
        if (result.cancelled) return;
        if (result.conflict) {
          branchConflictData = {
            currentBranch: result.conflict.currentBranch,
            currentIssueNumber: result.conflict.currentIssueNumber,
            targetIssueNumber: issueCtx.number,
            targetIssueTitle: issueCtx.title,
            dirtyWorkingTree: result.conflict.dirtyWorkingTree,
          };
          pendingLaunch = { type, model, issueCtx, name, sessionDir, claudeSessionId, mcpProfile };
          showBranchConflict = true;
          return;
        }
        issueBranch = result.issueBranch;
        worktreePath = result.worktreePath;
        targetBranch = result.targetBranch;
        sessionDir = result.sessionDir;
      }

      // Claude may decide on its own to isolate work via the native EnterWorktree
      // tool; the project must be prepared for that before the process starts,
      // since it only reads its memory files once at launch.
      if (type !== 'shell' && tab.dir) {
        try {
          await App.EnsureProjectWorktreeSetup(tab.dir);
        } catch (err) {
          console.error('[EnsureProjectWorktreeSetup]', err);
        }
      }

      // Built here, not before the issue setup: the MCP profile resolves
      // against the pane's FINAL directory (a project .mcp.json lives in the
      // issue worktree, not in the tab dir).
      const argv = buildClaudeArgv(type, model, resolvedClaudePath, resolvedCodexPath, resolvedGeminiPath, {
        sessionId: claudeSessionId,
        mcpProfile,
        mcpConfigPath: await resolveMCPConfigPath(sessionDir, mcpProfile),
      });

      const sessionId = await App.CreateSession(argv, sessionDir, 24, 80, type);
      if (sessionId) {
        let paneBranch = issueBranch;
        if (!paneBranch) {
          try { paneBranch = await App.GetGitBranch(sessionDir); } catch {}
        }
        tabStore.addPane(tab.id, sessionId, name, type, model,
          issueCtx?.number, issueCtx?.title, issueBranch, worktreePath, paneBranch,
          targetBranch, false, 'terminal', '', claudeSessionId, mcpProfile);
        if (issueCtx) {
          App.LinkSessionIssue(sessionId, issueCtx.number, issueCtx.title, issueBranch, sessionDir);
          setTimeout(() => {
            const prompt = buildIssuePrompt(issueCtx);
            App.WriteToSession(sessionId, encodeForPty(prompt + '\n'));
          }, 1500);
        }
      }
    } catch (err) { console.error('[handleLaunch] CreateSession failed:', err); }
  }

  async function handleBranchConflictChoice(e: CustomEvent<{ action: 'switch' | 'stay' | 'worktree' }>) {
    showBranchConflict = false;
    const launch = pendingLaunch;
    pendingLaunch = null;
    branchConflictData = null;
    if (!launch) return;

    const tab = $activeTab;
    if (!tab) return;
    const { type, model, issueCtx, name, claudeSessionId, mcpProfile } = launch;

    try {
      const resolved = await resolveBranchConflict(e.detail.action, launch.sessionDir, issueCtx);
      if (resolved.cancelled) return;

      const argv = buildClaudeArgv(type, model, resolvedClaudePath, resolvedCodexPath, resolvedGeminiPath, {
        sessionId: claudeSessionId,
        mcpProfile,
        mcpConfigPath: await resolveMCPConfigPath(resolved.sessionDir, mcpProfile),
      });
      const sessionId = await App.CreateSession(argv, resolved.sessionDir, 24, 80, type);
      if (sessionId) {
        let paneBranch = resolved.issueBranch;
        if (!paneBranch) {
          try { paneBranch = await App.GetGitBranch(resolved.sessionDir); } catch {}
        }
        tabStore.addPane(tab.id, sessionId, name, type, model,
          issueCtx.number, issueCtx.title, resolved.issueBranch, resolved.worktreePath, paneBranch,
          resolved.targetBranch, false, 'terminal', '', claudeSessionId, mcpProfile);
        App.LinkSessionIssue(sessionId, issueCtx.number, issueCtx.title, resolved.issueBranch, resolved.sessionDir);
        setTimeout(() => {
          const prompt = buildIssuePrompt(issueCtx);
          App.WriteToSession(sessionId, encodeForPty(prompt + '\n'));
        }, 1500);
      }
    } catch (err) { console.error('[handleBranchConflictChoice] failed:', err); }
  }

  function handleLaunchForIssue(e: CustomEvent<{ number: number; title: string; body: string; labels: string[] }>) {
    launchIssueContext = e.detail;
    showLaunchDialog = true;
  }

  function handleDashboardNavigate(e: CustomEvent<{ tabId: string; paneId: string }>) {
    const { tabId, paneId } = e.detail;
    showDashboard = false;
    workspace.setView('terminals');
    tabStore.setActiveTab(tabId);
    tabStore.focusPane(tabId, paneId);
  }

  async function checkProjectInit(dir: string) {
    if (!dir) return;
    try {
      const initialized = await App.IsProjectInitialized(dir);
      projectInitialized = initialized;
      if (initialized) {
        App.GetActiveSkills(dir).then(ids => { activeSkillCount = ids?.length ?? 0; }).catch(() => {});
      } else {
        activeSkillCount = 0;
        skillPickerDir = dir;
        skillPickerMode = 'init';
        showSkillPicker = true;
      }
    } catch {}
  }

  async function handleSkillPickerDone(e: CustomEvent<{ skillIds: string[] }>) {
    showSkillPicker = false;
    const dir = skillPickerDir;
    const mode = skillPickerMode;
    skillPickerDir = '';
    if (dir) {
      try {
        if (mode === 'edit') {
          await App.UpdateProjectSkills(dir, e.detail.skillIds);
        } else {
          await App.InitProject(dir, e.detail.skillIds);
          projectInitialized = true;
        }
        activeSkillCount = e.detail.skillIds.length;
      } catch (err) { console.error('[SkillPicker]', err); }
    }
  }

  function handleSkillPickerSkip() {
    showSkillPicker = false;
    const dir = skillPickerDir;
    skillPickerDir = '';
    if (dir) {
      App.InitProject(dir, []).catch(() => {});
      projectInitialized = true;
    }
  }

  function openSkillEditor() {
    const dir = $activeTab?.dir ?? '';
    if (!dir) return;
    skillPickerDir = dir;
    skillPickerMode = 'edit';
    showSkillPicker = true;
  }

  /** The tab a pane belongs to. Usually the active one, but in focus mode a
   *  pane of another tab can be open as a floating window, and its events must
   *  reach its own tab, not the one it floats over. */
  function paneTab(paneId: string) {
    return $allTabs.find((t) => t.panes.some((p) => p.id === paneId)) ?? $activeTab;
  }

  function handleClosePane(e: CustomEvent<{ paneId: string; sessionId?: SessionRef }>) {
    const tab = paneTab(e.detail.paneId);
    if (!tab) return;
    const pane = tab.panes.find((p) => p.id === e.detail.paneId);
    if (!pane) return;
    if (!confirm(`"${pane.name || 'Pane'}" wirklich schließen?`)) return;
    // A pane with an active worktree is not removed automatically — the worktree
    // stays on disk and remains reachable via the ⎇ dropdown. Warn so the user
    // does not silently orphan it (spec 5.6).
    if (pane.worktreePath && pane.finishPhase === '') {
      if (!confirm('Dieses Pane hat einen aktiven Worktree. Trotzdem schließen?\n\n(Der Worktree bleibt liegen und ist weiterhin über das ⎇-Dropdown erreichbar. Zum Mergen/Aufräumen den ✓-Button nutzen.)')) return;
    }
    closePaneSession(pane);
    tabStore.closePane(tab.id, pane.id);
  }

  function handleMaximizePane(e: CustomEvent<{ paneId: string }>) {
    const tab = paneTab(e.detail.paneId);
    if (tab) tabStore.toggleMaximize(tab.id, e.detail.paneId);
  }

  function handleFocusPane(e: CustomEvent<{ paneId: string }>) {
    const tab = paneTab(e.detail.paneId);
    if (tab) tabStore.focusPane(tab.id, e.detail.paneId);
  }

  function handleRenamePane(e: CustomEvent<{ paneId: string; name: string }>) {
    const tab = paneTab(e.detail.paneId);
    if (tab) tabStore.renamePane(tab.id, e.detail.paneId, e.detail.name);
  }

  async function handleRestartPane(e: CustomEvent<{ paneId: string; sessionId: SessionRef; mode: PaneMode; model: string; name: string; keepConversation?: boolean }>) {
    const tab = paneTab(e.detail.paneId);
    if (!tab) return;
    const { paneId, sessionId, mode, model, name } = e.detail;
    // Read the MCP profile off the pane BEFORE closing it, so a restart keeps
    // the pane's server set instead of silently reverting to "all servers".
    const mcpProfile = tab.panes.find((p) => p.id === paneId)?.mcpProfile || '';
    const slot = layoutMode === 'focus' ? slotIndexOf(tab.id, paneId) : -1;
    const old = tab.panes.find((p) => p.id === paneId);
    if (e.detail.keepConversation && old) {
      if (!confirm($t('terminal.restartConfirm'))) return;
      const id = await restartKeepingConversation(tab.id, tab.dir || '', old, resolvedClaudePath, resolvedCodexPath, resolvedGeminiPath);
      if (id) placePane(tab.id, id, slot);
      else alert($t('terminal.restartFailed'));
      return;
    }
    App.CloseSession(sessionId);
    tabStore.closePane(tab.id, paneId);
    // Restart = fresh session, but still pin an id so it stays toggle-able to chat.
    const sid = mode.startsWith('claude') ? genSessionId() : '';
    const argv = buildClaudeArgv(mode, model, resolvedClaudePath, resolvedCodexPath, resolvedGeminiPath, {
      sessionId: sid,
      mcpProfile,
      mcpConfigPath: await resolveMCPConfigPath(tab.dir || '', mcpProfile),
    });
    try {
      const newSessionId = await App.CreateSession(argv, tab.dir || '', 24, 80, mode);
      if (newSessionId) placePane(tab.id, tabStore.addPane(tab.id, newSessionId, name, mode, model,
        null, '', '', '', '', '', false, 'terminal', '', sid, mcpProfile), slot);
    } catch (err) { console.error('[handleRestartPane] failed:', err); }
  }

  async function handleToggleDisplay(e: CustomEvent<{ paneId: string }>) {
    const tab = paneTab(e.detail.paneId);
    if (!tab) return;
    const pane = tab.panes.find((p) => p.id === e.detail.paneId);
    if (!pane) return;
    const { name, mode, model } = pane;
    // The toggle replaces the pane with a new one; that one takes its place.
    const slot = layoutMode === 'focus' ? slotIndexOf(tab.id, pane.id) : -1;

    if (pane.display === 'chat') {
      // Chat → Terminal: resume the same claude session so the conversation is
      // preserved (claude --resume replays the history into the TUI).
      let resumeId = '';
      if (pane.conversationId) {
        try {
          const conv = await App.GetConversation(tab.dir || '', pane.conversationId);
          resumeId = (conv as any)?.session_id || '';
        } catch {}
        App.CloseChatSession(pane.conversationId);
      }
      tabStore.closePane(tab.id, pane.id);
      // Keep the pane resumable after the toggle: reuse the resumed id, or pin a
      // fresh one for claude panes that never got a session id yet.
      const sid = resumeId || (mode.startsWith('claude') ? genSessionId() : '');
      const mcpProfile = pane.mcpProfile || '';
      const argv = buildClaudeArgv(mode, model, resolvedClaudePath, resolvedCodexPath, resolvedGeminiPath, {
        ...(resumeId ? { resumeId } : { sessionId: sid }),
        mcpProfile,
        mcpConfigPath: await resolveMCPConfigPath(tab.dir || '', mcpProfile),
      });
      try {
        const newSessionId = await App.CreateSession(argv, tab.dir || '', 24, 80, mode);
        if (newSessionId) placePane(tab.id, tabStore.addPane(tab.id, newSessionId, name, mode, model,
          null, '', '', '', '', '', false, 'terminal', '', sid, mcpProfile), slot);
      } catch (err) { console.error('[toggleDisplay→terminal] failed:', err); }
    } else {
      // Terminal → Chat: an interactive terminal session id is NOT a resumable
      // `claude -p` conversation, so passing it as --resume reliably fails with
      // "No conversation found" and costs a doomed cold start (~11s) before the
      // self-heal restarts fresh. Start the chat fresh instead — a single cold
      // start. (We still keep the id on the pane so toggling back to terminal can
      // resume the interactive session.)
      const resumeId = pane.claudeSessionId || '';
      App.CloseSession(pane.sessionId);
      tabStore.closePane(tab.id, pane.id);
      const provider = mode.startsWith('codex') ? 'codex' : mode.startsWith('gemini') ? 'gemini' : 'claude';
      try {
        // The chat keeps the terminal pane's MCP profile, and so does the pane
        // for the way back.
        const mcpProfile = pane.mcpProfile || '';
        const conv = await App.CreateConversation(provider, model || '', tab.dir || '', modeToPermissionMode(mode), '', mcpProfile);
        placePane(tab.id, tabStore.addPane(tab.id, NO_SESSION, name, mode, model || '', null, '', '', '', '', '', false, 'chat', conv.id, resumeId, mcpProfile), slot);
      } catch (err) { console.error('[toggleDisplay→chat] failed:', err); }
    }
  }

  function handleSendCommand(e: CustomEvent<{ text: string }>) {
    // The command palette takes the keyboard itself, so this goes by who had
    // it before: the floating pane, or the active tab's focused pane.
    const float = floatHasKeyboard ? get(floatingPane) : null;
    const tab = float ? $allTabs.find((t) => t.id === float.tabId) : $activeTab;
    if (!tab) return;
    const focusedPane = float ? tab.panes.find((p) => p.id === float.paneId) : tab.panes.find((p) => p.focused);
    if (focusedPane) App.WriteToSession(focusedPane.sessionId, encodeForPty(e.detail.text + '\n'));
    showCommandPalette = false;
  }

  function handleNavigateFile(e: CustomEvent<{ path: string; dir?: string }>) {
    const rel = e.detail.path;
    // PaneGrid sends the pane's own tab directory; it differs from the active
    // tab's when the link was clicked in a floating pane of another project.
    const dir = e.detail.dir ?? $activeTab?.dir ?? '';
    // Resolve relative path against working directory
    const fullPath = rel.match(/^[A-Z]:|^\//) ? rel : (dir ? dir.replace(/\\/g, '/').replace(/\/$/, '') + '/' + rel.replace(/\\/g, '/') : rel);
    previewFilePath = fullPath;
  }

  async function handleTogglePin() {
    const pinned = !$config.sidebar_pinned;
    config.update(c => ({ ...c, sidebar_pinned: pinned }));
    workspace.setSidebarPinned(pinned);
    try { await App.SaveConfig({ ...$config, sidebar_pinned: pinned }); } catch {}
    if (pinned) workspace.openSidebar($workspace.sidebarView || 'explorer');
  }

  function handleSidebarFile(e: CustomEvent<{ path: string }>) {
    previewFilePath = e.detail.path;
  }

  let _prevActiveTabId = '';
  $: {
    const id = $activeTab?.id ?? '';
    if (id && id !== _prevActiveTabId) {
      if (_prevActiveTabId !== '' && $workspace.activeView === 'dashboard') workspace.setView('terminals');
      _prevActiveTabId = id;
    }
  }

  // Sync showDashboard with workspace store for backward compatibility
  $: showDashboard = $workspace.activeView === 'dashboard';

  $: totalCost = (() => {
    let sum = 0;
    for (const tab of $allTabs) {
      for (const pane of tab.panes) {
        if (pane.cost) { const val = parseFloat(pane.cost.replace('$', '')); if (!isNaN(val)) sum += val; }
      }
    }
    return sum > 0 ? `$${sum.toFixed(2)}` : '';
  })();

  // Build a map of issue number -> activity/cost for all panes with linked issues
  $: paneIssues = (() => {
    const map: Record<number, { activity: string; cost: string }> = {};
    for (const tab of $allTabs) {
      for (const pane of tab.panes) {
        if (pane.issueNumber && pane.running) {
          map[pane.issueNumber] = { activity: pane.activity, cost: pane.cost };
        }
      }
    }
    return map;
  })();

  $: totalPanes = $allTabs.reduce((sum, t) => sum + t.panes.length, 0);
  $: currentPanes = $activeTab?.panes.length ?? 0;
  $: canChangeDir = currentPanes === 0;
  $: tabInfo = `Tab ${($allTabs.findIndex((t) => t.id === $activeTab?.id) ?? 0) + 1}/${$allTabs.length}  Pane ${currentPanes}/${MAX_PANES_PER_TAB}`;

  $: layoutMode = layoutModeOf($config.layout?.mode);
  $: warnedOf = (p: { sessionId: string }) => hasWarnings($briefings[p.sessionId]);
  $: waitingAll = attentionList($allTabs, $activeTab?.id ?? '', warnedOf);
  $: showWaitCounter = layoutMode !== 'focus' || !!$activeTab?.panes.some((p) => p.maximized);

  // Whether the keyboard was last in the floating pane. Dialogs (command
  // palette, rename) take focus without changing it, so a command sent from
  // the palette still goes where the user was typing.
  let floatHasKeyboard = false;

  // The ref of the pane the user is looking at; '' for none. Read by the
  // toast rule, which never fires for this pane.
  // Unix seconds; states older than this never toast (a reattach re-sends them).
  const windowStartedAt = Math.floor(Date.now() / 1000);
  let lookedAtRef = '';
  // The pane being looked at: the floating one while it has the keyboard,
  // otherwise the active tab's focused pane. A function call, so only the
  // arguments are dependencies (CLAUDE.md).
  $: trackLookedAt($allTabs, $activeTab, $floatingPane, floatHasKeyboard);
  function trackLookedAt(tabs: typeof $allTabs, tab: typeof $activeTab, float: typeof $floatingPane, floatKeys: boolean) {
    let pane = null;
    if (float && floatKeys) pane = tabs.find((t) => t.id === float.tabId)?.panes.find((p) => p.id === float.paneId) ?? null;
    else if (tab) pane = tab.panes.find((p) => p.id === tab.focusedPaneId) ?? null;
    lookedAtRef = pane?.sessionId ?? '';
    seenTracker.look(seenTargetOf(pane));
  }
  onMount(() => {
    const onFocus = () => seenTracker.windowFocus(true);
    const onBlur = () => seenTracker.windowFocus(false);
    window.addEventListener('focus', onFocus);
    window.addEventListener('blur', onBlur);
    seenTracker.windowFocus(document.hasFocus());
    return () => { window.removeEventListener('focus', onFocus); window.removeEventListener('blur', onBlur); };
  });
  function trackKeyboardOwner(e: FocusEvent) {
    const el = e.target as HTMLElement | null;
    if (!el?.closest) return;
    if (el.closest('.slot-float')) floatHasKeyboard = true;
    else if (el.closest('.tab-layers')) floatHasKeyboard = false;
  }

  // A floating window closes when its pane is gone, when its own tab became
  // the active one (there it has its slot), or when the grid layout is back.
  // Called as a function so only the arguments are dependencies (CLAUDE.md).
  $: pruneFloating($allTabs, $activeTab?.id ?? '', layoutMode);
  function pruneFloating(tabs: typeof $allTabs, activeId: string, mode: LayoutMode) {
    const ref = get(floatingPane);
    if (ref && (mode !== 'focus' || !floatingStillValid(ref, tabs, activeId))) floatingPane.set(null);
  }

  /** Ctrl+Shift+J: the next pane that waits, from any tab. */
  function jumpToNextWaiting() {
    nextAttention(layoutMode);
  }

  // Reflect the focused pane in the native window title (distinguishes multi-window).
  // Only $activeTab is a reactive dependency; the dedup lives inside the function so
  // Svelte does not track _lastWindowTitle (see CLAUDE.md $: footgun note).
  let _lastWindowTitle = '';
  function syncWindowTitle(tab: typeof $activeTab, version: string, blocking: number) {
    const title = windowTitle(tab, version, blocking);
    if (title === _lastWindowTitle) return;
    _lastWindowTitle = title;
    Window.SetTitle(title).catch(() => {});
  }
  $: blockingCount = waitingAll.filter((e) => e.rank <= 1).length;
  $: syncWindowTitle($activeTab, appVersion, blockingCount);

  // The taskbar number follows the blocked count; the call only goes out on a
  // change. A function, so only the argument is a dependency (CLAUDE.md).
  let _lastBadge = -1;
  function syncBadge(n: number) {
    if (n === _lastBadge) return;
    _lastBadge = n;
    App.SetAttentionBadge(n).catch(() => {});
  }
  // Only the main window: the overlay sits on its button, and a detached window
  // counts only its own tabs.
  $: if (_isMain) syncBadge(blockingCount);

  async function handleChangeDir() {
    const tab = $activeTab;
    if (!tab || tab.panes.length > 0) return;
    try {
      const dir = await App.SelectDirectory(tab.dir);
      if (dir) {
        tabStore.setTabDir(tab.id, dir);
        App.RecordOpenedDir(dir).catch(() => {});
      }
    } catch (err) { console.error('[handleChangeDir]', err); }
  }

  function handleProjectCreate(e: CustomEvent<{ name: string; dir: string }>) {
    tabStore.addTab(e.detail.name, e.detail.dir);
    App.RecordOpenedDir(e.detail.dir).catch(() => {});
  }

  async function handleSetupFinish(e: CustomEvent<{ language: Language; claudeEnabled: boolean; codexEnabled: boolean; geminiEnabled: boolean }>) {
    const { language, claudeEnabled, codexEnabled, geminiEnabled } = e.detail;
    showSetupDialog = false;
    await setLanguage(language);
    const updated = {
      ...$config,
      language,
      setup_done: true,
      claude_enabled: claudeEnabled,
      codex_enabled: codexEnabled,
      gemini_enabled: geminiEnabled,
    };
    config.set(updated);
    try { await App.SaveConfig(updated); } catch {}
  }

  async function handleSetupLangChange(e: CustomEvent<{ lang: Language }>) {
    await setLanguage(e.detail.lang);
  }

  function handleCrashEnable() {
    showCrashDialog = false;
    App.EnableLogging(true);
    config.update(c => ({ ...c, logging_enabled: true }));
  }

  function requestCloseTab(tabId: string) {
    const tab = $allTabs.find((t) => t.id === tabId);
    if (tab && tabNeedsCloseConfirm(tab)) {
      pendingCloseTabId = tabId;
    } else {
      closeTabWithSessions(tabId);
    }
  }

  function confirmCloseTab() {
    closeTabWithSessions(pendingCloseTabId);
    pendingCloseTabId = '';
  }

  async function updateIssueCount() {
    const tab = $activeTab;
    issueCount = await fetchIssueCount(tab?.dir || '');
  }

  function handleAskUserAnswer(e: CustomEvent<{ sessionId: SessionRef; answer: string }>) {
    showAskUser = false;
    App.AnswerAskUser(e.detail.sessionId, e.detail.answer).catch(err => console.error('[AnswerAskUser]', err));
  }

  function handleAskUserDismiss(e: CustomEvent<{ sessionId: SessionRef }>) {
    showAskUser = false;
    App.DismissAskUser(e.detail.sessionId).catch(() => {});
  }

  function handleCreateIssue() {
    editIssueData = null;
    showIssueDialog = true;
  }

  function handleEditIssue(e: CustomEvent<any>) {
    editIssueData = {
      number: e.detail.number,
      title: e.detail.title,
      body: e.detail.body || '',
      labels: e.detail.labels || [],
      state: e.detail.state || 'OPEN',
    };
    showIssueDialog = true;
  }

  function handleIssueSaved() {
    showIssueDialog = false;
    editIssueData = null;
    updateIssueCount();
  }

  async function handleCommitPush(e: CustomEvent<{ paneId: string; sessionId: SessionRef }>) {
    const { sessionId } = e.detail;
    const tab = paneTab(e.detail.paneId);
    if (!tab) return;
    const dir = tab.dir || '';
    try {
      const suggestion = await App.GenerateCommitSuggestion(dir, []);
      const type = suggestion.type || 'chore';
      const scope = suggestion.scope ? `(${suggestion.scope})` : '';
      const desc = suggestion.description || 'update';
      const msg = `${type}${scope}: ${desc}`;
      App.WriteToSession(sessionId, encodeForPty(`git add -A && git commit -m '${msg.replace(/'/g, "'\\''")}' && git push\n`));
    } catch (err) {
      console.error('[handleCommitPush] failed:', err);
      App.WriteToSession(sessionId, encodeForPty(`git add -A && git commit -m 'chore: update' && git push\n`));
    }
  }

  // --- Worktree finish flow -------------------------------------------------

  /** True when a pane of THIS window owns the given session id. */
  function ownsSession(sessionId: SessionRef): boolean {
    for (const tab of get(allTabs)) {
      if (tab.panes.some((p) => p.sessionId === sessionId)) return true;
    }
    return false;
  }

  function findPaneBySession(sessionId: SessionRef) {
    for (const tab of get(allTabs)) {
      const pane = tab.panes.find((p) => p.sessionId === sessionId);
      if (pane) return pane;
    }
    return null;
  }

  function findPaneLocation(sessionId: SessionRef) {
    for (const tab of get(allTabs)) {
      const pane = tab.panes.find((p) => p.sessionId === sessionId);
      if (pane) return { tab, pane };
    }
    return null;
  }

  function startFinish(sessionId: SessionRef) {
    const pane = findPaneBySession(sessionId);
    if (!pane?.worktreePath) return;
    // Detected worktrees carry a target branch (from hook detection); the prompt
    // is a v1 fallback for legacy worktrees without a stored target.
    const t = pane.targetBranch || window.prompt('Ziel-Branch für den Merge:', branch || 'alpha-main') || '';
    if (!t) return;
    const mode = pane.mode === 'shell' ? 'shell' : 'claude';
    tabStore.setFinishPhase(sessionId, 'preparing');
    App.StartWorktreeFinish(sessionId, pane.worktreePath, pane.branch, t, mode);
    if (mode === 'shell') {
      // Shell panes have no Claude to prepare the merge — MTUI stages, commits
      // and rebases itself via the staging dialog (backend set phase 'preparing').
      openShellStaging(sessionId, pane.worktreePath, t);
    }
  }

  // Files matching build artefacts / secrets are deselected by default so a shell
  // finish never blindly commits them.
  const stagingDeselect = /\.env|node_modules|dist\/|build\//;

  async function openShellStaging(sessionId: SessionRef, wtPath: string, target: string) {
    let files: { path: string; status: string; selected: boolean }[] = [];
    try {
      const changed = await App.GetWorktreeChangedFiles(wtPath);
      files = (changed || []).map((f: any) => ({
        path: f.path,
        status: f.status,
        selected: !stagingDeselect.test(f.path),
      }));
    } catch (err) {
      console.error('GetWorktreeChangedFiles failed', err);
    }
    finishDialog = {
      ...finishDialog,
      visible: true,
      sessionId,
      state: 'staging',
      worktreePath: wtPath,
      targetBranch: target,
      files,
      commitMessage: '',
      rebaseConflict: false,
      reason: '',
      cleanupFailed: false,
    };
  }

  // Runs the commit (optional) + rebase, then hands back to the shared verify gate.
  // A rebase conflict flips the dialog into a rebase-specific blocked state.
  async function runShellStage(sessionId: SessionRef, wtPath: string, target: string,
                               paths: string[], message: string) {
    try {
      if (paths.length > 0) {
        await App.CommitWorktreeFiles(wtPath, paths, message);
      }
      await App.RebaseWorktreeOntoTarget(wtPath, target);
    } catch (err) {
      console.error('shell stage/rebase failed', err);
      finishDialog = {
        ...finishDialog,
        visible: true,
        state: 'blocked',
        rebaseConflict: true,
        reason: `Rebase auf ${target} fehlgeschlagen — Konflikte im Terminal auflösen oder Rebase abbrechen.`,
      };
      return;
    }
    // Success: the shared verify gate emits finish-ready/blocked and reopens the
    // dialog in the matching state.
    App.CheckWorktreeFinish(sessionId);
  }

  function handleFinishWorktree(e: CustomEvent<{ paneId: string; sessionId: SessionRef }>) {
    startFinish(e.detail.sessionId);
  }

  async function handleQuickAction(e: CustomEvent<{ sessionId: SessionRef; prompt: string }>) {
    try {
      await sendQuickAction(e.detail.sessionId, e.detail.prompt);
    } catch (err) {
      console.error('[handleQuickAction] AddToQueue failed:', err);
    }
  }

  function handleRetryFinish(sessionId: SessionRef) {
    startFinish(sessionId);
  }

  function handleCancelFinish(e: CustomEvent<{ sessionId: SessionRef }>) {
    App.CancelWorktreeFinish(e.detail.sessionId);
    tabStore.setFinishPhase(e.detail.sessionId, '');
  }

  async function relaunchPaneAfterFinish(sessionId: SessionRef, mainRoot: string, mode: string) {
    const loc = findPaneLocation(sessionId);
    if (!loc) return;
    const { tab, pane } = loc;
    const slot = layoutMode === 'focus' ? slotIndexOf(tab.id, pane.id) : -1;
    tabStore.closePane(tab.id, pane.id);
    const sid = mode !== 'shell' ? genSessionId() : '';
    const mcpProfile = pane.mcpProfile || '';
    const argv = mode !== 'shell'
      ? buildClaudeArgv(pane.mode, pane.model, resolvedClaudePath, resolvedCodexPath, resolvedGeminiPath, {
          sessionId: sid,
          mcpProfile,
          mcpConfigPath: await resolveMCPConfigPath(mainRoot, mcpProfile),
        })
      : [];
    try {
      const newId = await App.CreateSession(argv, mainRoot, 24, 80, pane.mode);
      if (newId) {
        placePane(tab.id, tabStore.addPane(tab.id, newId, pane.name, pane.mode, pane.model,
          null, '', '', '', '', '', false, 'terminal', '', sid, mcpProfile), slot);
      }
    } catch (err) { console.error('[relaunchPaneAfterFinish] failed:', err); }
  }

  async function handleIssueAction(e: CustomEvent<{ paneId: string; sessionId: SessionRef; issueNumber: number; action: string }>) {
    const { sessionId, issueNumber, action } = e.detail;
    const tab = paneTab(e.detail.paneId);
    if (!tab) return;
    const dir = tab.dir || '';

    if (action === 'commit') {
      try {
        const suggestion = await App.GenerateCommitSuggestion(dir, []);
        const type = suggestion.type || 'chore';
        const scope = suggestion.scope ? `(${suggestion.scope})` : '';
        const desc = suggestion.description || 'update';
        const msg = `${type}${scope}: ${desc} (#${issueNumber})`;
        App.WriteToSession(sessionId, encodeForPty(`git add -A && git commit -m '${msg.replace(/'/g, "'\\''")}' && git push\n`));
      } catch {
        App.WriteToSession(sessionId, encodeForPty(`git add -A && git commit -m 'chore: update (#${issueNumber})' && git push\n`));
      }
    } else if (action === 'pr') {
      App.WriteToSession(sessionId, encodeForPty(`gh pr create --title "Closes #${issueNumber}" --body "Resolves #${issueNumber}" --fill\n`));
    } else if (action === 'closeIssue') {
      try {
        await App.UpdateIssue(dir, issueNumber, '', '', 'closed');
        updateIssueCount();
      } catch (err) { console.error('[handleIssueAction] close failed:', err); }
    }
  }
</script>

<div class="app">
  <TabBar
    activeTabId={$activeTab?.id ?? ''}
    isDashboard={$workspace.activeView === 'dashboard'}
    on:addTab={() => (showProjectDialog = true)}
    on:showDashboard={() => workspace.setView('dashboard')}
    on:closeDashboard={() => workspace.setView('terminals')}
    on:editSkills={openSkillEditor}
    on:closeTab={(e) => requestCloseTab(e.detail.tabId)}
  />
  <Toolbar
    paneCount={currentPanes}
    maxPanes={MAX_PANES_PER_TAB}
    tabDir={$activeTab?.dir ?? ''}
    {canChangeDir}
    waiting={waitingAll}
    showCounter={showWaitCounter}
    {layoutMode}
    on:newTerminal={() => (showLaunchDialog = true)}
    on:toggleSidebar={() => workspace.toggleSidebar()}
    on:changeDir={handleChangeDir}
    on:openCommands={() => (showCommandPalette = true)}
  />

  <div class="content">
    <LeftNav {issueCount} {appVersion} on:openSettings={() => (showSettingsDialog = true)} />
    <Sidebar visible={$workspace.activeView === 'terminals' && $workspace.sidebarView !== null} dir={$activeTab?.dir ?? ''} {issueCount} {paneIssues} {conflictFiles} {conflictOperation} initialView={$workspace.sidebarView || 'explorer'} pinned={$config.sidebar_pinned} on:close={() => workspace.closeSidebar()} on:togglePin={handleTogglePin} on:selectFile={handleSidebarFile} on:createIssue={handleCreateIssue} on:editIssue={handleEditIssue} on:launchForIssue={handleLaunchForIssue} />
    {#if $workspace.activeView === 'dashboard'}
      <DashboardView on:navigate={handleDashboardNavigate} on:undock={() => App.OpenDashboardWindow()} />
    {:else if $workspace.activeView === 'terminals'}
      <div class="tab-layers">
        {#each $allTabs as tab (tab.id)}
          <div class="tab-layer" class:active={tab.id === $activeTab?.id}>
            <!-- Every tab's grid is rendered, not just the active one, so a
                 throw inside one of them would abort this whole update flush
                 and leave the window without any terminal. Contain it here.
                 PaneGrid.boundary.test.ts pins down that the boundary catches
                 a throw coming out of a child's reactive statement. -->
            <svelte:boundary>
              <PaneGrid
                tabId={tab.id}
                panes={tab.panes}
                active={tab.id === $activeTab?.id}
                tabDir={tab.dir || ''}
                tabName={tab.name}
                layoutMode={layoutMode}
                colFractions={tab.colFractions}
                rowFractions={tab.rowFractions}
                on:closePane={handleClosePane}
                on:maximizePane={handleMaximizePane}
                on:focusPane={handleFocusPane}
                on:renamePane={handleRenamePane}
                on:restartPane={handleRestartPane}
                on:toggleDisplayPane={handleToggleDisplay}
                on:issueAction={handleIssueAction}
                on:commitPush={handleCommitPush}
                on:finishWorktree={handleFinishWorktree}
                on:quickAction={handleQuickAction}
                on:cancelFinish={handleCancelFinish}
                on:navigateFile={handleNavigateFile}
                on:splitPane={() => (showLaunchDialog = true)}
              />
              {#snippet failed(error, reset)}
                <div class="tab-error">
                  <p class="tab-error-title">{$t('tabError.title')}</p>
                  <p class="tab-error-message">{errorMessage(error)}</p>
                  <p class="tab-error-hint">{$t('tabError.hint')}</p>
                  <button class="tab-error-reset" on:click={reset}>{$t('tabError.reset')}</button>
                </div>
              {/snippet}
            </svelte:boundary>
          </div>
        {/each}
        {#if previewFilePath}
          <FilePreview filePath={previewFilePath} dir={$activeTab?.dir ?? ''} on:close={() => (previewFilePath = '')} />
        {/if}
      </div>
    {:else if $workspace.activeView === 'kanban'}
      <KanbanBoard dir={$activeTab?.dir ?? ''} />
    {/if}
  </div>

  <Footer {branch} {repoURL} {totalCost} {tabInfo} {commitAgeMinutes} {conflictCount} {conflictOperation} {updateAvailable} {latestVersion} {downloadURL} {canApplyUpdate} {updateStatus} {updateError} {appVersion} {projectInitialized} skillCount={activeSkillCount} on:editSkills={openSkillEditor} on:applyUpdate={applyUpdate} />
  <LaunchDialog visible={showLaunchDialog} issueContext={launchIssueContext} {claudeDetected} {codexDetected} {geminiDetected} on:launch={handleLaunch} on:openSettings={() => { showLaunchDialog = false; showSettingsDialog = true; }} on:close={() => { showLaunchDialog = false; launchIssueContext = null; }} />
  <ProjectDialog visible={showProjectDialog} on:create={handleProjectCreate} on:close={() => (showProjectDialog = false)} />
  <SettingsDialog visible={showSettingsDialog} on:close={() => (showSettingsDialog = false)} on:updateChecked={(e) => applyUpdateInfo(e.detail)} on:saved={async () => { try { resolvedClaudePath = (await App.GetResolvedClaudePath()) || 'claude'; claudeDetected = await App.IsClaudeDetected(); } catch {} try { resolvedCodexPath = (await App.GetResolvedCodexPath()) || 'codex'; codexDetected = await App.IsCodexDetected(); } catch {} try { resolvedGeminiPath = (await App.GetResolvedGeminiPath()) || 'gemini'; geminiDetected = await App.IsGeminiDetected(); } catch {} }} />
  <CommandPalette visible={showCommandPalette} on:send={handleSendCommand} on:close={() => (showCommandPalette = false)} />
  <SetupDialog visible={showSetupDialog} {claudeDetected} {codexDetected} {geminiDetected} on:finish={handleSetupFinish} on:langChange={handleSetupLangChange} on:close={() => { showSetupDialog = false; }} />
  <CrashDialog visible={showCrashDialog} on:enable={handleCrashEnable} on:dismiss={() => (showCrashDialog = false)} />
  <CloseTabConfirmDialog
    visible={!!pendingCloseTabId}
    tabName={$allTabs.find((t) => t.id === pendingCloseTabId)?.name ?? ''}
    paneCount={$allTabs.find((t) => t.id === pendingCloseTabId)?.panes.length ?? 0}
    on:confirm={confirmCloseTab}
    on:cancel={() => (pendingCloseTabId = '')}
  />
  <IssueDialog visible={showIssueDialog} dir={$activeTab?.dir ?? ''} editIssue={editIssueData} on:saved={handleIssueSaved} on:close={() => { showIssueDialog = false; editIssueData = null; }} />
  <SkillPicker visible={showSkillPicker} dir={skillPickerDir} mode={skillPickerMode} on:done={handleSkillPickerDone} on:skip={handleSkillPickerSkip} on:close={() => { showSkillPicker = false; skillPickerDir = ''; }} />
  <BranchConflictDialog
    visible={showBranchConflict}
    currentBranch={branchConflictData?.currentBranch ?? ''}
    currentIssueNumber={branchConflictData?.currentIssueNumber ?? 0}
    targetIssueNumber={branchConflictData?.targetIssueNumber ?? 0}
    targetIssueTitle={branchConflictData?.targetIssueTitle ?? ''}
    dirtyWorkingTree={branchConflictData?.dirtyWorkingTree ?? false}
    on:choose={handleBranchConflictChoice}
    on:close={() => { showBranchConflict = false; pendingLaunch = null; branchConflictData = null; }}
  />
  <AskUserDialog
    visible={showAskUser}
    sessionId={askUserSessionId}
    sessionName={askUserSessionName}
    question={askUserQuestion}
    options={askUserOptions}
    on:answer={handleAskUserAnswer}
    on:dismiss={handleAskUserDismiss}
  />
  <WorktreeFinishDialog
    {...finishDialog}
    on:confirm={() => { tabStore.setFinishPhase(finishDialog.sessionId, 'merging'); finishDialog.visible = false; App.FinishWorktree(finishDialog.sessionId); }}
    on:retry={() => { finishDialog.visible = false; handleRetryFinish(finishDialog.sessionId); }}
    on:retryCleanup={() => { tabStore.setFinishPhase(finishDialog.sessionId, 'merging'); finishDialog.visible = false; App.FinishWorktree(finishDialog.sessionId); }}
    on:cancel={() => { finishDialog.visible = false; App.CancelWorktreeFinish(finishDialog.sessionId); tabStore.setFinishPhase(finishDialog.sessionId, ''); }}
    on:stageCommit={(e) => runShellStage(finishDialog.sessionId, finishDialog.worktreePath, finishDialog.targetBranch, e.detail.files, e.detail.message)}
    on:rebaseOnly={() => runShellStage(finishDialog.sessionId, finishDialog.worktreePath, finishDialog.targetBranch, [], '')}
    on:abortRebase={() => { finishDialog.visible = false; App.AbortWorktreeRebase(finishDialog.worktreePath); App.CancelWorktreeFinish(finishDialog.sessionId); tabStore.setFinishPhase(finishDialog.sessionId, ''); }}
    on:resolveInTerminal={() => (finishDialog.visible = false)}
    on:close={() => (finishDialog.visible = false)}
  />
</div>

<style>
  :global(*) { margin: 0; padding: 0; box-sizing: border-box; }
  :global(body) {
    font-family: var(--font-sans, -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif);
    background: var(--bg); color: var(--fg); overflow: hidden;
  }
  .app { display: flex; flex-direction: column; height: 100vh; overflow: hidden; }
  .content { display: flex; flex: 1; overflow: hidden; }
  .tab-layers { position: relative; flex: 1; overflow: hidden; }
  .tab-layer {
    position: absolute; inset: 0;
    display: flex; flex-direction: column;
    visibility: hidden; pointer-events: none;
  }
  .tab-layer.active { visibility: visible; pointer-events: auto; }
  .tab-error {
    flex: 1;
    display: flex; flex-direction: column;
    align-items: center; justify-content: center;
    gap: 8px; padding: 24px; text-align: center;
  }
  .tab-error-title { margin: 0; font-size: 14px; color: var(--fg); }
  .tab-error-message {
    margin: 0; max-width: 520px;
    font-family: monospace; font-size: 12px; color: #ef4444;
    word-break: break-word;
  }
  .tab-error-hint { margin: 0; font-size: 12px; color: var(--fg-muted); }
  .tab-error-reset {
    margin-top: 4px; padding: 5px 16px;
    background: var(--accent); color: var(--bg);
    border: none; border-radius: 5px; cursor: pointer;
    font-size: 12px; font-weight: 600;
  }
  .tab-error-reset:hover { filter: brightness(1.2); }
  .placeholder-view {
    flex: 1; display: flex; flex-direction: column;
    align-items: center; justify-content: center;
    color: var(--fg-muted, #a6adc8); gap: 0.5rem;
  }
  .placeholder-icon { font-size: 3rem; opacity: 0.3; }
  .placeholder-view h3 { color: var(--fg, #cdd6f4); font-size: 1.2rem; }
  .placeholder-view p { font-size: 0.85rem; }
</style>
