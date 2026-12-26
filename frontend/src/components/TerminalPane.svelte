<script lang="ts">
  import { onMount, onDestroy, createEventDispatcher } from 'svelte';
  import { t } from '../stores/i18n';
  import { createTerminal, getTerminalTheme, buildFontFamily, attachWebglRenderer, detachWebglRenderer, DEFAULT_SCROLLBACK } from '../lib/terminal';
  import { pasteToSession, readClipboard, copySelection, writeTextToSession } from '../lib/clipboard';
  import { encodeForPty } from '../lib/claude';
  import { PendingOutput } from '../lib/output-buffer';
  import { InputGate, isTextKey, repeatKey, playReplay, RELEASE_DELAY_MS, REBUILD_RETRY_MS, REBUILD_TIMEOUT_MS, type ReplaySegment } from '../lib/terminal-rebuild';
  import { sendNotification } from '../lib/notifications';
  import { playBell, audioMuted } from '../lib/audio';
  import { tabStore, type Pane } from '../stores/tabs';
  import { sessionNumber, type SessionRef } from '../lib/sessionRef';
  import { seenTargetOf } from '../lib/seenTracker';
  import { seenTracker } from '../lib/seen';
  import { currentTheme } from '../stores/theme';
  import { config } from '../stores/config';
  import * as App from '../../wailsjs/go/backend/App';
  import { EventsOn } from '../../wailsjs/runtime/runtime';
  import { openExternal } from '../lib/external-links';
  import { isUrl, LOCALHOST_REGEX } from '../lib/links';
  import { noUsableGpu } from '../lib/gpu';
  import QueuePanel from './QueuePanel.svelte';
  import PaneTitlebar from './PaneTitlebar.svelte';
  import TerminalSearch from './TerminalSearch.svelte';
  import ContextMenu from './ContextMenu.svelte';
  export let pane: Pane;
  export let paneIndex: number = 0;
  export let active: boolean = true;
  export let tabId: string = '';
  export let tabDir: string = '';

  const dispatch = createEventDispatcher();
  const calm = noUsableGpu(); // still marks instead of pulses

  let containerEl: HTMLDivElement;
  let termInstance: ReturnType<typeof createTerminal> | null = null;
  let resizeObserver: ResizeObserver | null = null;
  let cleanupFn: (() => void) | null = null;

  let zoomTimer: ReturnType<typeof setTimeout> | null = null;
  let resizeTimer: ReturnType<typeof setTimeout> | null = null;
  // Flush timer lives at component scope so onDestroy can cancel it.
  let flushTimer: ReturnType<typeof setTimeout> | null = null;
  let isZooming = false;
  let showQueue = false;
  let queueCount = 0;
  let queueCleanup: (() => void) | null = null;
  let showSearch = false;
  let searchRef: TerminalSearch;
  let ctxMenuVisible = false;
  let ctxMenuX = 0;
  let ctxMenuY = 0;
  let ctxHasSelection = false;
  let wheelHandler: ((e: WheelEvent) => void) | null = null;
  const seenLocalhostUrls = new Set<string>();

  // Exposed inside onMount so the reactive tab-activation block can flush buffered
  // data when this pane's tab becomes active.
  let triggerFlushOnActivate: (() => void) | null = null;

  // Exposed inside onMount so the reactive tab-activation block can lazily create
  // the xterm.js instance when this pane's tab is first activated.
  let triggerMountTerminal: (() => void) | null = null;

  // What the pane shows about a rebuild: nothing, that it waits, or that the
  // host does not answer, with a way out.
  let rebuildState: '' | 'waiting' | 'failed' = '';
  let rebuildTimer: ReturnType<typeof setTimeout> | null = null;
  let destroyed = false;

  // Exposed inside onMount for the "try again" button.
  let retryRebuild: (() => void) | null = null;

  // Exposed inside onMount: throw the terminal away and mark it for a rebuild.
  let dropTerminal: (() => boolean) | null = null;

  // From the mount of a released pane until its replay is parsed: the
  // terminal's size and modes belong to the replay, so nothing may fit it and
  // input waits (lib/terminal-rebuild.ts).
  let rebuilding = false;
  const inputGate = new InputGate();

  /** Fit the terminal to the pane and tell the PTY. */
  function fitToPane(): { rows: number; cols: number } | undefined {
    if (!termInstance || rebuilding) return undefined;
    termInstance.fitAddon.fit();
    const dims = termInstance.fitAddon.proposeDimensions();
    if (dims) App.ResizeSession(pane.sessionId, dims.rows, dims.cols);
    return dims;
  }

  function handleLink(_event: MouseEvent, uri: string) {
    if (isUrl(uri)) {
      openExternal(uri);
    } else {
      // Strip :line:col suffix so the sidebar gets a clean file path
      const path = uri.replace(/:\d+(:\d+)?$/, '');
      dispatch('navigateFile', { path });
    }
  }

  function openSearch() {
    showSearch = true;
    requestAnimationFrame(() => searchRef?.open());
  }

  function closeSearch() {
    showSearch = false;
    termInstance?.terminal.focus();
  }

  // --- Pane sleeping (issue #180) -------------------------------------------
  // A sleeping pane keeps its session id and its xterm.js scrollback; only the
  // process tree is gone. Waking restarts claude with --resume into the same
  // backend session, so nothing here may dispose or re-create the terminal.
  const SLEEPABLE_MODES = ['claude', 'claude-auto', 'claude-yolo'];
  let waking = false;

  $: canSleep = SLEEPABLE_MODES.includes(pane.mode);
  $: sleepEnabled = canSleep && pane.activity === 'done';
  $: sleepHint = sleepEnabled
    ? 'Prozess beenden, Verlauf behalten – Klick weckt das Pane wieder auf.'
    : pane.activity === 'sleeping'
      ? 'Pane schläft bereits – Klick oder Tastendruck weckt es auf.'
      : pane.activity === 'resuming'
        ? 'Pane wacht gerade auf.'
        : 'Nur ein fertiges Pane kann einschlafen.';

  async function sleepPane() {
    try {
      await App.SuspendSession(pane.sessionId);
    } catch (err) {
      console.error('[sleepPane] failed:', err);
    }
  }

  /** Wake a sleeping pane. Triggered by user gestures on THIS pane only
   *  (click, keyboard input) — a tab switch must never wake several panes. */
  async function wakePane() {
    if (waking || pane.activity !== 'sleeping') return;
    waking = true;
    try {
      await App.ResumeSession(pane.sessionId);
      // The resumed claude inherits the PTY's start geometry, so re-send the
      // pane's real size — otherwise the woken TUI renders at 24x80.
      fitToPane();
    } catch (err) {
      console.error('[wakePane] failed:', err);
    } finally {
      waking = false;
    }
  }

  // First look at a pane that was restored asleep: start it. One try per pane;
  // if it fails the pane stays asleep and a click tries again (wakePane). The
  // real size goes first, so the agent draws its transcript only once.
  let firstStartTried = false;
  async function startDormant(rows: number, cols: number) {
    if (firstStartTried || !pane.dormant) return;
    firstStartTried = true;
    try { await App.ResizeSession(pane.sessionId, rows, cols); } catch { /* starts at 24x80 */ }
    await wakePane();
  }

  function handlePaneMouseDown() {
    dispatch('focus', { paneId: pane.id });
    if (pane.activity === 'sleeping') void wakePane();
  }

  function pasteFromClipboard() {
    // Read now, sent in its turn: the clipboard may change until then.
    const text = readClipboard();
    inputGate.run(() => pasteToSession(pane.sessionId, termInstance?.terminal ?? null, text));
  }

  function handleContextMenu(e: MouseEvent) {
    e.preventDefault();
    ctxMenuX = e.clientX;
    ctxMenuY = e.clientY;
    ctxHasSelection = termInstance?.terminal.hasSelection() ?? false;
    ctxMenuVisible = true;
  }

  function closeContextMenu() {
    ctxMenuVisible = false;
  }

  function handleContextAction(e: CustomEvent<{ action: string }>) {
    const { action } = e.detail;
    ctxMenuVisible = false;

    if (!termInstance) return;

    switch (action) {
      case 'copy':
        void copySelection(termInstance.terminal);
        break;
      case 'paste':
        markTyped();
        pasteFromClipboard();
        break;
      case 'selectAll':
        termInstance.terminal.selectAll();
        break;
      case 'search':
        openSearch();
        break;
      case 'clear':
        termInstance.terminal.clear();
        break;
      case 'splitPane':
        dispatch('splitPane');
        break;
      case 'sleep':
        void sleepPane();
        break;
    }

    termInstance.terminal.focus();
  }

  onMount(() => {
    // Buffer + flush state — declared first so mountTerminal() and EventsOn can share them.
    // Hard cap per pane. A pane in a background tab does not drain at all, so a
    // misbehaving session (e.g. burst output from a broken repo) would otherwise
    // accumulate hundreds of MB and block the JS thread the moment its tab is
    // opened.
    //
    // Crossing the cap costs the pane its buffered scrollback (see the resync
    // path below), so it is set generously rather than tightly: 5 MB is nothing
    // next to WebView2's own footprint, and the only real price is that a pane
    // returning from the background needs ~1.6 s of 64 KB flushes to catch up.
    const MAX_PENDING_BYTES = 5 * 1024 * 1024; // 5 MB
    const pending = new PendingOutput(MAX_PENDING_BYTES);
    let flushScheduled = false;
    let isReady = false;
    let appCursorVisible = true; // track DECTCEM state across batches
    // Stagger flushes by session number (0-9 ms offset) to spread xterm.js work
    // across the 16ms frame instead of having all panes flush simultaneously.
    const FLUSH_DELAY = 16 + (sessionNumber(pane.sessionId) % 10);
    const HIDE_CURSOR = new Uint8Array([0x1b, 0x5b, 0x3f, 0x32, 0x35, 0x6c]); // \x1b[?25l
    const SHOW_CURSOR = new Uint8Array([0x1b, 0x5b, 0x3f, 0x32, 0x35, 0x68]); // \x1b[?25h

    // Find the last DECTCEM cursor show/hide in the data.
    // Returns true (show), false (hide), or null (no sequence found).
    function lastCursorVisible(data: Uint8Array): boolean | null {
      for (let i = data.length - 6; i >= 0; i--) {
        if (data[i] === 0x1b && data[i+1] === 0x5b && data[i+2] === 0x3f &&
            data[i+3] === 0x32 && data[i+4] === 0x35) {
          if (data[i+5] === 0x68) return true;  // \x1b[?25h — show
          if (data[i+5] === 0x6c) return false; // \x1b[?25l — hide
        }
      }
      return null;
    }

    // Max bytes to send to xterm.js in a single write.
    // Bounds VT100 parse time per cycle to ~5 ms and prevents a large accumulated
    // buffer from blocking the JS thread when a tab is first activated.
    const MAX_BYTES_PER_FLUSH = 65536; // 64 KB
    // Unfocused panes in the same tab flush less aggressively (no cursor blinking, etc.).
    const FLUSH_DELAY_UNFOCUSED = 200; // ms

    // After parse: hide cursor if it landed in Claude Code's "park zone"
    // (status bar = last row, past col 40). The ❯ input cursor sits on the
    // second-to-last row (col < 40) and is not affected.
    function hideParkedCursor() {
      if (!appCursorVisible || !termInstance) return;
      const t = termInstance.terminal;
      const active = (t as any).buffer?.active;
      if (!active) return;
      if (active.cursorY >= t.rows - 1 && active.cursorX >= 40) {
        t.write(HIDE_CURSOR);
      }
    }

    function flushOutput() {
      if (!termInstance || !isReady || pending.isEmpty) {
        flushScheduled = false;
        return;
      }

      // Drain up to MAX_BYTES_PER_FLUSH bytes to bound parse time per cycle.
      const merged = pending.drain(MAX_BYTES_PER_FLUSH);
      if (!merged) {
        flushScheduled = false;
        return;
      }
      const total = merged.length;
      // Update persistent cursor state if this batch contains a DECTCEM sequence.
      const batchState = lastCursorVisible(merged);
      if (batchState !== null) appCursorVisible = batchState;
      const suffix = appCursorVisible ? SHOW_CURSOR : HIDE_CURSOR;
      // Wrap: hide cursor → data → restore app's intended cursor state.
      const buf = new Uint8Array(HIDE_CURSOR.length + total + suffix.length);
      buf.set(HIDE_CURSOR, 0);
      buf.set(merged, HIDE_CURSOR.length);
      buf.set(suffix, HIDE_CURSOR.length + total);
      termInstance.terminal.write(buf, hideParkedCursor);

      if (!pending.isEmpty) {
        // Keep draining — unfocused panes at reduced rate to yield JS thread.
        flushTimer = setTimeout(flushOutput, pane.focused ? FLUSH_DELAY : FLUSH_DELAY_UNFOCUSED);
      } else {
        flushScheduled = false;
        flushTimer = null;
      }
    }

    // Ask the backend to repaint this pane from its VT100 mirror. Sustained
    // output that outruns the drain rate overflows repeatedly, so only one
    // request is in flight at a time — each repaint replaces the previous one in
    // the backend's queue anyway.
    let resyncInFlight = false;
    function requestResync() {
      if (resyncInFlight) return;
      resyncInFlight = true;
      App.ResyncSession(pane.sessionId).finally(() => {
        resyncInFlight = false;
      });
    }

    // released: the terminal was given away. Output is dropped until the
    // replay that contains it arrives in the same event stream.
    let released = false;

    dropTerminal = () => {
      if (released || rebuilding || (!termInstance && pending.isEmpty)) return false;
      if (flushTimer) { clearTimeout(flushTimer); flushTimer = null; }
      flushScheduled = false;
      isReady = false;
      pending.clear();
      termInstance?.dispose();
      termInstance = null;
      released = true;
      return true;
    };

    function setRebuildTimer(fn: () => void, ms: number) {
      if (rebuildTimer) clearTimeout(rebuildTimer);
      rebuildTimer = setTimeout(fn, ms);
    }

    // Ask the host for the replay. takeReplay goes on when it arrives, however
    // late that is and whichever attempt brought it.
    let attempt = 0;
    async function rebuildTerminal() {
      const mine = ++attempt;
      rebuilding = true;
      inputGate.close();
      if (rebuildState !== 'failed') rebuildState = 'waiting';
      setRebuildTimer(rebuildFailed, REBUILD_TIMEOUT_MS);
      const queued = await App.RebuildSession(pane.sessionId).catch(() => false);
      if (!queued && mine === attempt && released && !destroyed) rebuildFailed();
    }

    // Without the replay the terminal does not know the program's modes, so
    // input stays shut: a paste would go out unprotected.
    function rebuildFailed() {
      inputGate.discard();
      rebuildState = 'failed';
      setRebuildTimer(rebuildTerminal, REBUILD_RETRY_MS);
    }

    retryRebuild = () => {
      rebuildState = 'waiting';
      void rebuildTerminal();
    };

    // A replay always counts, asked for or not: the backend has left out of
    // the stream what it contains.
    let nextReplay: ReplaySegment[] | null = null;
    let replaying = false;
    function takeReplay(segments: ReplaySegment[], rest: Uint8Array) {
      if (!termInstance) return; // released again; the next look asks anew
      if (rebuildTimer) { clearTimeout(rebuildTimer); rebuildTimer = null; }
      // The pane said that nothing gets through; what was typed since stays out.
      if (rebuildState === 'failed') inputGate.discard();
      if (flushTimer) { clearTimeout(flushTimer); flushTimer = null; }
      flushScheduled = false;
      isReady = false;
      released = false;
      rebuilding = true;
      inputGate.close();
      pending.clear();
      if (rest.length > 0) pending.push(rest);
      nextReplay = segments;
      if (!replaying) void playReplays(termInstance.terminal);
    }

    async function playReplays(terminal: NonNullable<typeof termInstance>['terminal']) {
      replaying = true;
      while (nextReplay) {
        const segments = nextReplay;
        nextReplay = null;
        appCursorVisible = true;
        await playReplay(terminal, segments, (b64) => {
          const bytes = decodeBase64(b64);
          appCursorVisible = lastCursorVisible(bytes) ?? appCursorVisible;
          return bytes;
        });
      }
      replaying = false;
      if (termInstance?.terminal === terminal) finishRebuild();
    }

    function finishRebuild() {
      rebuilding = false;
      rebuildState = '';
      hideParkedCursor();
      fitToPane();
      isReady = true;
      // The terminal got the focus before it knew that the program wants to
      // hear about it.
      const t = termInstance?.terminal;
      if (t?.modes.sendFocusMode && t.textarea && document.activeElement === t.textarea) {
        App.WriteToSession(pane.sessionId, encodeForPty('\x1b[I'));
      }
      inputGate.open();
      scheduleFlush();
    }

    // A dropped backlog may have switched modes, which a repaint does not
    // bring back. A hidden pane therefore starts over from the host.
    async function onOverflow() {
      if (!(await releaseIfHidden())) requestResync();
    }

    function scheduleFlush() {
      if (!termInstance || !isReady || !active || flushScheduled) return;
      flushScheduled = true;
      flushTimer = setTimeout(flushOutput, pane.focused ? FLUSH_DELAY : FLUSH_DELAY_UNFOCUSED);
    }

    // When the tab is activated, cancel any pending timer and flush immediately.
    triggerFlushOnActivate = () => {
      if (!isReady || pending.isEmpty) return;
      if (flushTimer !== null) {
        clearTimeout(flushTimer);
        flushTimer = null;
        flushScheduled = false;
      }
      scheduleFlush();
    };

    // Pre-built lookup table for fast base64 decoding (avoids intermediate string from atob)
    const B64 = new Uint8Array(128);
    'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/'.split('').forEach((c, i) => B64[c.charCodeAt(0)] = i);

    function decodeBase64(b64: string): Uint8Array {
      // Strip trailing padding
      let len = b64.length;
      while (len > 0 && b64[len - 1] === '=') len--;
      const outLen = (len * 3 >>> 2);
      const out = new Uint8Array(outLen);
      let j = 0;
      for (let i = 0; i < len; i += 4) {
        const a = B64[b64.charCodeAt(i)];
        const b = B64[b64.charCodeAt(i + 1)];
        const c = i + 2 < len ? B64[b64.charCodeAt(i + 2)] : 0;
        const d = i + 3 < len ? B64[b64.charCodeAt(i + 3)] : 0;
        out[j++] = (a << 2) | (b >> 4);
        if (j < outLen) out[j++] = ((b & 0xF) << 4) | (c >> 2);
        if (j < outLen) out[j++] = ((c & 0x3) << 6) | d;
      }
      return out;
    }

    // Wails v3: payload is in event.data ([]TerminalOutputEvent { id, data })
    // Inactive panes buffer data silently — scheduleFlush() is a no-op when !active.
    cleanupFn = EventsOn('terminal:output-batch', (event: any) => {
      const items: Array<{ id: SessionRef; data: string; rebuild?: ReplaySegment[] }> = event.data;
      if (!Array.isArray(items)) return;
      let gotData = false;
      for (const item of items) {
        if (item.id !== pane.sessionId) continue;
        const bytes = decodeBase64(item.data);

        // Scan for localhost URLs
        const mode = $config.localhost_auto_open;
        if (mode !== 'off') {
          const decoded = new TextDecoder().decode(bytes);
          LOCALHOST_REGEX.lastIndex = 0;
          let urlMatch;
          while ((urlMatch = LOCALHOST_REGEX.exec(decoded)) !== null) {
            const url = urlMatch[0];
            if (!seenLocalhostUrls.has(url)) {
              seenLocalhostUrls.add(url);
              if (mode === 'auto') {
                openExternal(url);
                sendNotification($t('terminal.devServer'), $t('terminal.urlOpened', { url }));
              } else {
                sendNotification($t('terminal.devServer'), $t('terminal.urlDetected', { url }));
              }
            }
          }
        }

        if (item.rebuild) {
          takeReplay(item.rebuild, bytes);
          gotData = true;
          continue;
        }
        if (released) continue;

        if (pending.push(bytes)) {
          // Backlog overflowed and was dropped. Resuming with the bytes that
          // arrived after it would splice a hole into the VT100 stream, which
          // xterm.js can never parse back into a correct screen — the pane would
          // stay garbled for good (#157). Ask the backend to repaint from its
          // own VT100 mirror instead; the repaint is queued into the same output
          // stream, so it lands after anything still in flight.
          void onOverflow();
        }
        gotData = true;
      }
      if (gotData) scheduleFlush();
    });

    // Prevent native paste – we handle Ctrl+V manually via attachCustomKeyEventHandler
    // to use the Wails clipboard API. Without this, the browser paste event also fires,
    // causing double-paste through xterm.js onData.
    containerEl.addEventListener('paste', (e) => e.preventDefault(), true);

    wheelHandler = (e: WheelEvent) => {
      if (!e.ctrlKey || !termInstance) return;
      // Capture-phase + stopPropagation: own the Ctrl+wheel gesture before
      // xterm's own viewport wheel handler (scroll) consumes it.
      e.preventDefault();
      e.stopPropagation();
      const baseSize = $config.font_size || 10;
      const currentDelta = pane.zoomDelta || 0;
      const newDelta = e.deltaY < 0 ? currentDelta + 1 : currentDelta - 1;
      const effectiveSize = baseSize + newDelta;
      if (effectiveSize >= 8 && effectiveSize <= 32) {
        isZooming = true;
        termInstance.terminal.options.fontSize = effectiveSize;
        if (tabId) tabStore.setZoomDelta(tabId, pane.id, newDelta);
        if (zoomTimer) clearTimeout(zoomTimer);
        zoomTimer = setTimeout(() => {
          fitToPane();
          isZooming = false;
        }, 150);
      }
    };
    containerEl.addEventListener('wheel', wheelHandler, { passive: false, capture: true });

    resizeObserver = new ResizeObserver(() => {
      if (!termInstance || isZooming) return;
      // A container with no size has nothing to fit to; fitting anyway would
      // shrink the PTY to the fit addon's 2x1 minimum and rewrap the TUI.
      if (!containerEl.clientWidth || !containerEl.clientHeight) return;
      if (resizeTimer) clearTimeout(resizeTimer);
      resizeTimer = setTimeout(fitToPane, 100);
    });
    resizeObserver.observe(containerEl);

    // Wails v3: queue:update payload is the session ID directly in event.data
    queueCleanup = EventsOn('queue:update', (event: any) => {
      const sid: SessionRef = event.data;
      if (sid === pane.sessionId) {
        App.GetQueue(pane.sessionId).then(items => {
          queueCount = items.filter((i: any) => i.status !== 'done').length;
        });
      }
    });

    // Lazy xterm.js creation: only mount the terminal when this pane's tab is active.
    // Inactive panes buffer PTY data in `pending` until their tab is first opened.
    // This reduces simultaneous xterm.js instances from N-tabs to 1-2, freeing the
    // JS thread from N concurrent rAF loops, ResizeObservers and VT100 parse jobs.
    function mountTerminal() {
      if (termInstance) return; // idempotent guard
      termInstance = createTerminal($currentTheme, handleLink, $config.font_family, ($config.font_size || 10) + (pane.zoomDelta || 0), $config.terminal_scrollback);
      termInstance.terminal.open(containerEl);
      // WebGL renderer: offloads rendering to GPU, significantly faster than DOM renderer.
      // Must be called after open() — needs a live canvas element in the DOM.
      attachWebglRenderer(termInstance.terminal);

      if (released) void rebuildTerminal();
      else requestAnimationFrame(() => {
        termInstance?.fitAddon.fit();
        const dims = termInstance?.fitAddon.proposeDimensions();
        if (pane.dormant) void startDormant(dims?.rows ?? 24, dims?.cols ?? 80);
        else if (dims) App.ResizeSession(pane.sessionId, dims.rows, dims.cols);
        // Give the shell time to process the resize before showing output.
        // This prevents cursor-hopping from the initial 24x80 → real size transition.
        setTimeout(() => {
          isReady = true;
          if (!pending.isEmpty) {
            scheduleFlush();
          }
        }, 50);
      });

      // The first fit runs before web fonts have finished loading and before the
      // flex layout fully settles, so the grid can be sized against fallback
      // glyph metrics — the view then looks slightly offset until a later reflow.
      // Re-fit once fonts are ready so the initial sizing is correct.
      document.fonts.ready.then(() => { fitToPane(); });

      termInstance.terminal.attachCustomKeyEventHandler((e: KeyboardEvent) => {
        if (e.type !== 'keydown') return true;
        if (e.ctrlKey && e.key === 'v') {
          e.preventDefault();
          markTyped();
          pasteFromClipboard();
          return false;
        }
        if (e.ctrlKey && e.key === 'c' && termInstance?.terminal.hasSelection()) {
          // preventDefault so the WebView's native copy (which sees no DOM
          // selection in the canvas-rendered terminal) can't race and clobber
          // the clipboard write we just issued.
          e.preventDefault();
          void copySelection(termInstance.terminal);
          return false;
        }
        if (e.ctrlKey && e.key === 'f') { openSearch(); return false; }
        if (e.ctrlKey && ['z', 'n', 't', 'w', 'b'].includes(e.key)) return false;
        if (e.ctrlKey && e.key >= '1' && e.key <= '9') return false;
        // Ctrl+Shift+J belongs to the app (next waiting pane). Plain Ctrl+J
        // stays with the terminal: it is a newline there, Claude Code uses it.
        if (e.ctrlKey && e.shiftKey && (e.key === 'J' || e.key === 'j')) return false;
        // Ctrl+Shift+K goes back to where the walk through waiting panes started.
        if (e.ctrlKey && e.shiftKey && (e.key === 'K' || e.key === 'k')) return false;
        if (inputGate.shut && !isTextKey(e)) {
          e.preventDefault();
          e.stopPropagation();
          markTyped();
          const again = repeatKey(e);
          inputGate.run(() => {
            lastSent = undefined;
            termInstance?.terminal.textarea?.dispatchEvent(again);
            return lastSent;
          });
          return false;
        }
        return true;
      });

      // A real keystroke; onData below also carries the terminal's own replies.
      termInstance.terminal.onKey(() => markTyped());

      termInstance.terminal.onData((data: string) => {
        // While a replay runs, a sequence is xterm.js answering a query the
        // program asked long ago. What the user types then arrives here as
        // text only; other keys wait as keys (see above).
        if (inputGate.shut && data.startsWith('\x1b')) return;
        if (inputGate.closed) inputGate.run(() => sendInput(data));
        else lastSent = sendInput(data);
      });

      let lastSent: Promise<unknown> | undefined;
      function sendInput(data: string): Promise<unknown> | undefined {
        // Typing into a sleeping pane means "I want it back". The keystroke is
        // dropped on purpose: it would land in a TUI that is still replaying.
        if (pane.activity === 'sleeping') {
          void wakePane();
          return undefined;
        }
        return App.WriteToSession(pane.sessionId, encodeForPty(data));
      }
    }

    // Mount immediately if already active; otherwise wait for tab activation.
    if (active) mountTerminal();
    triggerMountTerminal = mountTerminal;
  });

  // A pane whose tab stays in the background gives its WebGL context back
  // after a while and draws with the DOM renderer until it is shown again.
  // Each context holds a GPU canvas and a glyph atlas, only eight are handed
  // out, and a tab visited once kept its panes' contexts for good: the panes
  // that are actually on screen then fell back to the slow renderer. The
  // delay keeps quick back-and-forth between two tabs from rebuilding them.
  const WEBGL_RELEASE_DELAY_MS = 60_000;
  let webglReleaseTimer: ReturnType<typeof setTimeout> | null = null;

  // Called from `$:` with `active` as its only argument (see CLAUDE.md).
  function syncWebglWithTab(isActive: boolean) {
    if (isActive) {
      if (webglReleaseTimer) { clearTimeout(webglReleaseTimer); webglReleaseTimer = null; }
      if (termInstance) attachWebglRenderer(termInstance.terminal);
      return;
    }
    if (!termInstance || webglReleaseTimer) return;
    webglReleaseTimer = setTimeout(() => {
      webglReleaseTimer = null;
      if (termInstance && !active) detachWebglRenderer(termInstance.terminal);
    }, WEBGL_RELEASE_DELAY_MS);
  }
  $: syncWebglWithTab(active);

  // The rest of a hidden pane, scrollback and all, goes after ten minutes.
  let releaseTimer: ReturnType<typeof setTimeout> | null = null;

  /** Give the terminal away if nobody looks and the host can bring it back. */
  async function releaseIfHidden(): Promise<boolean> {
    if (active || !(await App.CanRebuildSession(pane.sessionId).catch(() => false))) return false;
    return !active && !!dropTerminal?.();
  }

  // Called from `$:` with `active` as its only argument (see CLAUDE.md).
  function syncReleaseWithTab(isActive: boolean) {
    if (releaseTimer) { clearTimeout(releaseTimer); releaseTimer = null; }
    if (!isActive) releaseTimer = setTimeout(() => { releaseTimer = null; void releaseIfHidden(); }, RELEASE_DELAY_MS);
  }
  $: syncReleaseWithTab(active);

  onDestroy(() => {
    destroyed = true;
    if (rebuildTimer) clearTimeout(rebuildTimer);
    if (releaseTimer) { clearTimeout(releaseTimer); releaseTimer = null; }
    if (webglReleaseTimer) { clearTimeout(webglReleaseTimer); webglReleaseTimer = null; }
    if (flushTimer) { clearTimeout(flushTimer); flushTimer = null; }
    if (cleanupFn) cleanupFn();
    if (queueCleanup) queueCleanup();
    if (wheelHandler && containerEl) containerEl.removeEventListener('wheel', wheelHandler, { capture: true });
    resizeObserver?.disconnect();
    termInstance?.dispose();
  });

  $: if (termInstance && $currentTheme) {
    const theme = getTerminalTheme($currentTheme);
    if ($config.terminal_color) {
      theme.cursor = $config.terminal_color;
      // Use contrast color so the character inside the block cursor is readable
      const rgb = parseInt($config.terminal_color.slice(1), 16);
      const brightness = ((rgb >> 16) & 0xff) * 0.299 +
                         ((rgb >> 8) & 0xff) * 0.587 +
                         (rgb & 0xff) * 0.114;
      theme.cursorAccent = brightness > 128 ? '#000000' : '#ffffff';
    }
    termInstance.terminal.options.theme = theme;
  }

  $: if (termInstance && $config) {
    const effectiveSize = ($config.font_size || 10) + (pane.zoomDelta || 0);
    const clampedSize = Math.max(8, Math.min(32, effectiveSize));
    const newFamily = buildFontFamily($config.font_family);

    let needsFit = false;
    if (termInstance.terminal.options.fontFamily !== newFamily) {
      termInstance.terminal.options.fontFamily = newFamily;
      needsFit = true;
    }
    if (termInstance.terminal.options.fontSize !== clampedSize) {
      termInstance.terminal.options.fontSize = clampedSize;
      needsFit = true;
    }
    const newScrollback = $config.terminal_scrollback || DEFAULT_SCROLLBACK;
    if (termInstance.terminal.options.scrollback !== newScrollback) {
      termInstance.terminal.options.scrollback = newScrollback;
    }
    if (needsFit) fitToPane();
  }

  // Lazy mount: create xterm.js when this pane's tab is first activated.
  // Must be declared before triggerFlushOnActivate so termInstance is set first.
  $: if (active && !termInstance && triggerMountTerminal) triggerMountTerminal();

  // When this pane's tab becomes active (or pane gains focus), flush buffered output.
  $: if ((active || pane.focused) && triggerFlushOnActivate) {
    triggerFlushOnActivate();
  }

  // Re-focus terminal when its tab becomes active or pane gets focused.
  // Guard: skip if an interactive element (input, textarea, select) already
  // has focus — prevents stealing focus from sidebar search, pane rename,
  // terminal search, queue panel, etc.
  $: if (active && pane.focused && termInstance) {
    const ae = document.activeElement;
    const isInteractive = ae instanceof HTMLInputElement ||
                          ae instanceof HTMLTextAreaElement ||
                          ae instanceof HTMLSelectElement ||
                          ae instanceof HTMLButtonElement;
    if (!isInteractive) {
      termInstance.terminal.focus();
    }
  }

  // Desktop notifications when Claude state changes and window is not focused
  let dropHighlight = false;

  function handleDragOver(e: DragEvent) {
    if (!e.dataTransfer) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'copy';
    dropHighlight = true;
  }

  function handleDragLeave() {
    dropHighlight = false;
  }

  function handleDrop(e: DragEvent) {
    e.preventDefault();
    dropHighlight = false;
    if (!e.dataTransfer) return;
    const text = e.dataTransfer.getData('text/plain');
    if (text) {
      markTyped();
      inputGate.run(() => writeTextToSession(pane.sessionId, text));
    }
  }

  // Input from the user means a finished or failed pane has been seen: a
  // keystroke (xterm's onKey), a paste or a drop. Not onData: it also carries
  // the terminal's automatic replies (focus reports under CSI ?1004h, DA/DSR
  // answers), so a pane that merely got the focus would count as seen at
  // once, before the 1 s rule. A sleeping pane is woken by typing, not seen.
  function markTyped() {
    if (pane.activity !== 'sleeping') seenTracker.typed(seenTargetOf(pane));
  }

  let lastNotifiedActivity = '';
  let needsInputAlerted = false;
  $: if (pane.activity !== lastNotifiedActivity) {
    const prev = lastNotifiedActivity;
    lastNotifiedActivity = pane.activity;
    // Reset alert flag when Claude finishes real work — allows next needsInput to fire
    if (pane.activity === 'done') needsInputAlerted = false;
    if (pane.mode !== 'shell') {
      const audio = $config.audio;
      const shouldPlayAudio = audio.enabled && !$audioMuted &&
        (audio.when_focused || !document.hasFocus());

      // Toasts come from the attention model (App.svelte); the pane only rings.
      if (pane.activity === 'done' && prev === 'active') {
        if (shouldPlayAudio) playBell('done', audio.volume, audio.done_sound || undefined);
      } else if ((pane.activity === 'waitingPermission' || pane.activity === 'waitingAnswer') && !needsInputAlerted) {
        needsInputAlerted = true;
        if (shouldPlayAudio) playBell('needsInput', audio.volume, audio.input_sound || undefined);
      }
    }
  }
</script>

<!-- svelte-ignore a11y-click-events-have-key-events -->
<!-- svelte-ignore a11y-no-static-element-interactions -->
<div
  class="terminal-pane"
  class:focused={pane.focused}
  class:activity-done={pane.activity === 'done'}
  class:activity-waiting={pane.activity === 'waitingPermission' || pane.activity === 'waitingAnswer'}
  class:calm
  class:drop-target={dropHighlight}
  on:mousedown={handlePaneMouseDown}
  on:dragover={handleDragOver}
  on:dragleave={handleDragLeave}
  on:drop={handleDrop}
>
  <PaneTitlebar
    {pane}
    {paneIndex}
    {queueCount}
    {tabDir}
    on:close
    on:maximize
    on:rename
    on:restart={() => dispatch('restart', { paneId: pane.id, sessionId: pane.sessionId, mode: pane.mode, model: pane.model, name: pane.name })}
    on:toggleDisplay
    on:toggleQueue={() => (showQueue = !showQueue)}
    on:issueAction
    on:commitPush
    on:finishWorktree
    on:quickAction
    on:cancelFinish
  />
  <QueuePanel sessionId={pane.sessionId} visible={showQueue} />
  {#if showSearch}
    <TerminalSearch
      bind:this={searchRef}
      searchAddon={termInstance?.searchAddon ?? null}
      on:close={closeSearch}
    />
  {/if}
  <div class="terminal-container" bind:this={containerEl} on:contextmenu={handleContextMenu}></div>
  {#if !pane.running}
    <div class="exited-overlay">
      <div class="exited-msg">{$t('terminal.processExited')}</div>
      <button class="restart-btn" on:click|stopPropagation={() => dispatch('restart', { paneId: pane.id, sessionId: pane.sessionId, mode: pane.mode, model: pane.model, name: pane.name })}>{$t('terminal.restart')}</button>
      <button class="close-btn-overlay" on:click|stopPropagation={() => dispatch('close', { paneId: pane.id, sessionId: pane.sessionId })}>{$t('terminal.close')}</button>
    </div>
  {/if}
  {#if rebuildState === 'waiting' && pane.running}
    <div class="rebuild-hint" role="status">{$t('terminal.rebuildWaiting')}</div>
  {:else if rebuildState === 'failed' && pane.running}
    <div class="exited-overlay" role="alert">
      <div class="exited-msg">{$t('terminal.rebuildFailed')}</div>
      <div class="rebuild-note">{$t('terminal.rebuildFailedNote')}</div>
      <button class="restart-btn" on:click|stopPropagation={() => retryRebuild?.()}>{$t('terminal.rebuildRetry')}</button>
      <button class="close-btn-overlay" on:click|stopPropagation={() => dispatch('restart', { paneId: pane.id, sessionId: pane.sessionId, mode: pane.mode, model: pane.model, name: pane.name, keepConversation: true })}>{$t('terminal.restart')}</button>
      <button class="close-btn-overlay" on:click|stopPropagation={() => dispatch('close', { paneId: pane.id, sessionId: pane.sessionId })}>{$t('terminal.close')}</button>
    </div>
  {/if}
  <ContextMenu
    visible={ctxMenuVisible}
    x={ctxMenuX}
    y={ctxMenuY}
    hasSelection={ctxHasSelection}
    {canSleep}
    {sleepEnabled}
    {sleepHint}
    on:action={handleContextAction}
    on:close={closeContextMenu}
  />

</div>

<style>
  /* Calm 1px frame; state is carried by a 2px colored top edge so the grid
   * reads at a glance without a wall of glowing borders. */
  .terminal-pane {
    position: relative; display: flex; flex-direction: column;
    background: var(--pane-bg);
    border: 1px solid var(--pane-border);
    border-top: 2px solid var(--pane-border);
    border-radius: 9px; overflow: hidden;
    transition: border-color 0.3s, box-shadow 0.3s;
  }

  .terminal-pane.focused {
    border-color: var(--pane-border-focused);
    box-shadow: 0 0 0 1px var(--pane-border-focused), 0 0 14px -4px var(--pane-border-focused);
  }

  .terminal-pane.drop-target {
    border-color: var(--accent);
    box-shadow: 0 0 12px rgba(76, 197, 106, 0.4), inset 0 0 4px rgba(76, 197, 106, 0.1);
  }

  .terminal-pane.activity-done {
    border-top-color: var(--status-running);
  }

  .terminal-pane.activity-waiting {
    border-top-color: var(--status-waiting);
    box-shadow: 0 0 16px -4px var(--status-waiting);
    animation: waiting-pulse 1.6s ease-in-out infinite;
  }

  /* No GPU: one waiting pane pulsing costs about a CPU core. The still mark is
     a ring in the waiting colour around the pane; the border keeps showing
     which pane has the focus. */
  .terminal-pane.activity-waiting.calm {
    box-shadow: 0 0 0 1px var(--status-waiting), 0 0 22px -2px var(--status-waiting);
    animation: none;
  }

  @keyframes waiting-pulse {
    0%, 100% { box-shadow: 0 0 16px -6px var(--status-waiting); }
    50% { box-shadow: 0 0 22px -2px var(--status-waiting); }
  }

  /* Right padding moved to .xterm so the scrollbar lives in .xterm's padding area.
   * .xterm-viewport (position:absolute, right:0) fills the padding box — scrollbar
   * appears there. The WebGL canvas only renders into the content box, so it can
   * never cover the scrollbar regardless of FitAddon's scrollBarWidth detection. */
  .terminal-container { flex: 1; padding: 4px; overflow: hidden; }
  .terminal-container :global(.xterm) { height: 100%; padding-right: 10px; }
  /* xterm helper textarea: used for keyboard input only, must never be visible.
   * position:fixed + off-screen ensures WebView2's OS-level caret does not bleed
   * through (opacity:0 alone is insufficient in some WebView2 versions). */
  .terminal-container :global(.xterm-helper-textarea) {
    position: fixed !important;
    top: -9999px !important;
    left: -9999px !important;
    opacity: 0 !important;
    caret-color: transparent !important;
  }
  /* Force visible scrollbar in WebView2 — overlay scrollbars auto-hide on Windows 11 */
  .terminal-container :global(.xterm-viewport)::-webkit-scrollbar {
    width: 10px;
    background: transparent;
  }
  .terminal-container :global(.xterm-viewport)::-webkit-scrollbar-thumb {
    background: rgba(255, 255, 255, 0.2);
    border-radius: 5px;
  }
  .terminal-container :global(.xterm-viewport)::-webkit-scrollbar-thumb:hover {
    background: rgba(255, 255, 255, 0.35);
  }

  .exited-overlay {
    position: absolute; inset: 30px 0 0 0;
    background: rgba(0, 0, 0, 0.75);
    display: flex; flex-direction: column;
    align-items: center; justify-content: center;
    gap: 10px; z-index: 10;
  }

  .exited-msg { color: var(--fg-muted); font-size: 14px; font-weight: 600; }

  .rebuild-note { color: var(--fg-muted); font-size: 12px; text-align: center; padding: 0 16px; }

  .rebuild-hint {
    position: absolute; top: 42px; left: 50%; transform: translateX(-50%);
    padding: 4px 12px; border-radius: 5px; z-index: 10; pointer-events: none;
    background: var(--bg-tertiary); color: var(--fg-muted); font-size: 12px;
  }

  .restart-btn {
    background: var(--accent); color: var(--bg); border: none;
    padding: 6px 20px; border-radius: 5px; cursor: pointer;
    font-size: 13px; font-weight: 600;
  }

  .restart-btn:hover { filter: brightness(1.2); }

  .close-btn-overlay {
    background: none; border: 1px solid var(--fg-muted);
    color: var(--fg-muted); padding: 4px 16px;
    border-radius: 5px; cursor: pointer; font-size: 12px;
  }

  .close-btn-overlay:hover { border-color: var(--fg); color: var(--fg); }
</style>
