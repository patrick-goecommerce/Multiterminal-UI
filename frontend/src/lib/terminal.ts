import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { SearchAddon } from '@xterm/addon-search';
import { WebglAddon } from '@xterm/addon-webgl';
import { createWebLinksAddon, registerFileLinkProvider, type LinkHandler } from './links';
import { registerOsc52Handler } from './clipboard';
import { gpuKind } from './gpu';
import { openExternal } from './external-links';

/** Curated list of monospace fonts. Order = priority for fallback chain. */
export const MONOSPACE_FONTS = [
  'Cascadia Code',
  'Cascadia Mono',
  'Fira Code',
  'JetBrains Mono',
  'Source Code Pro',
  'IBM Plex Mono',
  'Ubuntu Mono',
  'Hack',
  'Inconsolata',
  'Consolas',
  'Courier New',
] as const;

/** Default fallback chain used when no font is configured. */
export const DEFAULT_FONT_FAMILY = MONOSPACE_FONTS.map(f => `'${f}'`).join(', ') + ', monospace';

/**
 * Scrollback lines a pane falls back to when the config names none.
 *
 * Mirrors config.DefaultTerminalScrollback in the Go backend, which normally
 * supplies the value — this is the guard for the moment before the config has
 * loaded. The buffer lives in the WebView heap once per pane, so it scales with
 * the number of open panes rather than with any pane's output.
 */
export const DEFAULT_SCROLLBACK = 5000;

/**
 * Check if a font is available in the browser.
 * Uses document.fonts.check() with a test string at 16px.
 */
export function isFontAvailable(fontName: string): boolean {
  if (fontName === 'monospace') return true;
  try {
    return document.fonts.check(`16px "${fontName}"`);
  } catch {
    return false;
  }
}

/** Build a CSS font-family string from a configured font name. */
export function buildFontFamily(configuredFont: string): string {
  if (!configuredFont) return DEFAULT_FONT_FAMILY;
  return `'${configuredFont}', monospace`;
}

export interface TerminalInstance {
  terminal: Terminal;
  fitAddon: FitAddon;
  searchAddon: SearchAddon;
  dispose: () => void;
}

const baseOptions: Partial<import('@xterm/xterm').ITerminalOptions> = {
  cursorBlink: false,
  cursorStyle: 'bar',
  cursorInactiveStyle: 'none',
  allowProposedApi: true,
};

// Terminal themes matching the app themes
const terminalThemes: Record<string, import('@xterm/xterm').ITheme> = {
  // Matches the "konzept" app palette so the terminal background is identical to
  // the pane background (--pane-bg #0e1210) — no seam where the grid doesn't yet
  // fill the pane, and the semantic green/violet accents carry through.
  konzept: {
    background: '#0e1210',
    foreground: '#dadfd2',
    cursor: '#4cc56a',
    cursorAccent: '#0e1210',
    selectionBackground: '#4cc56a40',
    black: '#222a20',
    red: '#d65f5f',
    green: '#4cc56a',
    yellow: '#d6a85c',
    blue: '#6f9fd8',
    magenta: '#a184f4',
    cyan: '#5bbf8c',
    white: '#dadfd2',
    brightBlack: '#5a6457',
    brightRed: '#e07a7a',
    brightGreen: '#6fd989',
    brightYellow: '#e3bd76',
    brightBlue: '#8fb6e6',
    brightMagenta: '#b89ff7',
    brightCyan: '#7fcfa6',
    brightWhite: '#f0f3ea',
  },
  dark: {
    background: '#11111b',
    foreground: '#cdd6f4',
    cursor: '#f5e0dc',
    selectionBackground: '#45475a80',
    black: '#45475a',
    red: '#f38ba8',
    green: '#a6e3a1',
    yellow: '#f9e2af',
    blue: '#89b4fa',
    magenta: '#cba6f7',
    cyan: '#94e2d5',
    white: '#bac2de',
    brightBlack: '#585b70',
    brightRed: '#f38ba8',
    brightGreen: '#a6e3a1',
    brightYellow: '#f9e2af',
    brightBlue: '#89b4fa',
    brightMagenta: '#cba6f7',
    brightCyan: '#94e2d5',
    brightWhite: '#a6adc8',
  },
  light: {
    background: '#dce0e8',
    foreground: '#4c4f69',
    cursor: '#dc8a78',
    selectionBackground: '#ccd0da80',
    black: '#5c5f77',
    red: '#d20f39',
    green: '#40a02b',
    yellow: '#df8e1d',
    blue: '#1e66f5',
    magenta: '#8839ef',
    cyan: '#179299',
    white: '#acb0be',
    brightBlack: '#6c6f85',
    brightRed: '#d20f39',
    brightGreen: '#40a02b',
    brightYellow: '#df8e1d',
    brightBlue: '#1e66f5',
    brightMagenta: '#8839ef',
    brightCyan: '#179299',
    brightWhite: '#bcc0cc',
  },
  dracula: {
    background: '#1e1f29',
    foreground: '#f8f8f2',
    cursor: '#f8f8f2',
    selectionBackground: '#44475a80',
    black: '#21222c',
    red: '#ff5555',
    green: '#50fa7b',
    yellow: '#f1fa8c',
    blue: '#bd93f9',
    magenta: '#ff79c6',
    cyan: '#8be9fd',
    white: '#f8f8f2',
    brightBlack: '#6272a4',
    brightRed: '#ff6e6e',
    brightGreen: '#69ff94',
    brightYellow: '#ffffa5',
    brightBlue: '#d6acff',
    brightMagenta: '#ff92df',
    brightCyan: '#a4ffff',
    brightWhite: '#ffffff',
  },
  nord: {
    background: '#242933',
    foreground: '#eceff4',
    cursor: '#eceff4',
    selectionBackground: '#4c566a80',
    black: '#3b4252',
    red: '#bf616a',
    green: '#a3be8c',
    yellow: '#ebcb8b',
    blue: '#81a1c1',
    magenta: '#b48ead',
    cyan: '#88c0d0',
    white: '#e5e9f0',
    brightBlack: '#4c566a',
    brightRed: '#bf616a',
    brightGreen: '#a3be8c',
    brightYellow: '#ebcb8b',
    brightBlue: '#81a1c1',
    brightMagenta: '#b48ead',
    brightCyan: '#8fbcbb',
    brightWhite: '#eceff4',
  },
  solarized: {
    background: '#00212b',
    foreground: '#839496',
    cursor: '#839496',
    selectionBackground: '#073642',
    black: '#073642',
    red: '#dc322f',
    green: '#859900',
    yellow: '#b58900',
    blue: '#268bd2',
    magenta: '#d33682',
    cyan: '#2aa198',
    white: '#eee8d5',
    brightBlack: '#002b36',
    brightRed: '#cb4b16',
    brightGreen: '#586e75',
    brightYellow: '#657b83',
    brightBlue: '#839496',
    brightMagenta: '#6c71c4',
    brightCyan: '#93a1a1',
    brightWhite: '#fdf6e3',
  },
};

export function createTerminal(
  theme: string = 'dark',
  linkHandler?: LinkHandler,
  fontFamily?: string,
  fontSize?: number,
  scrollback?: number,
): TerminalInstance {
  const terminal = new Terminal({
    ...baseOptions,
    fontFamily: buildFontFamily(fontFamily || ''),
    fontSize: fontSize || 10,
    scrollback: scrollback || DEFAULT_SCROLLBACK,
    theme: terminalThemes[theme] || terminalThemes.dark,
    // OSC 8 hyperlinks bypass the WebLinksAddon. Without this option xterm
    // confirms and calls window.open(), which WebView2 turns into a bare popup.
    linkHandler: { activate: (_event, uri) => openExternal(uri) },
  });

  const fitAddon = new FitAddon();
  terminal.loadAddon(fitAddon);

  const searchAddon = new SearchAddon();
  terminal.loadAddon(searchAddon);

  let fileLinkDisposable: { dispose(): void } | undefined;
  if (linkHandler) {
    terminal.loadAddon(createWebLinksAddon(linkHandler));
    fileLinkDisposable = registerFileLinkProvider(terminal, linkHandler);
  }

  const osc52Disposable = registerOsc52Handler(terminal);

  return {
    terminal,
    fitAddon,
    searchAddon,
    dispose: () => {
      osc52Disposable.dispose();
      fileLinkDisposable?.dispose();
      searchAddon.dispose();
      fitAddon.dispose();
      terminal.dispose();
    },
  };
}

export function getTerminalTheme(theme: string): import('@xterm/xterm').ITheme {
  return terminalThemes[theme] || terminalThemes.dark;
}

// Track active WebGL contexts to stay below the browser/WebView2 limit.
// Most browsers allow ~16 simultaneous WebGL contexts; beyond that, the oldest
// contexts are lost, causing panes to crash or go blank.
const MAX_WEBGL_CONTEXTS = 8; // conservative limit — leaves headroom for other WebGL users
let activeWebglCount = 0;

// The addon a terminal currently renders with, and whether its pane still
// wants one. A pane in a background tab gives its context back
// (detachWebglRenderer); a context-loss retry must not bring it back behind
// the pane's back.
const webglAddons = new WeakMap<Terminal, WebglAddon>();
const webglWanted = new WeakSet<Terminal>();

/** Number of WebGL contexts currently held, for tests and diagnostics. */
export function webglContextCount(): number {
  return activeWebglCount;
}

/**
 * Load the WebGL renderer onto an already-opened terminal.
 * Must be called AFTER terminal.open(element). Calling it again for a
 * terminal that already renders with WebGL does nothing.
 * Falls back to DOM renderer silently if WebGL is unavailable or context limit reached.
 *
 * Without a GPU the browser still hands out WebGL contexts and draws them on
 * the CPU, which costs far more than the DOM renderer, in CPU and in memory.
 * There the DOM renderer stays. Its cells are not rounded down to whole
 * pixels, so the same pane holds somewhat fewer columns.
 */
export function attachWebglRenderer(terminal: Terminal): void {
  if (gpuKind() === 'software') return;
  webglWanted.add(terminal);
  if (webglAddons.has(terminal)) return;
  if (activeWebglCount >= MAX_WEBGL_CONTEXTS) {
    // DOM renderer stays active — avoids evicting older contexts.
    return;
  }
  let webgl: WebglAddon;
  try {
    webgl = new WebglAddon();
  } catch {
    return; // WebGL unavailable (e.g. software rendering) — DOM renderer stays active.
  }
  activeWebglCount++;
  // Decrement counter when the terminal or addon is disposed, whichever way.
  const origDispose = webgl.dispose.bind(webgl);
  let disposed = false;
  webgl.dispose = () => {
    if (!disposed) {
      disposed = true;
      activeWebglCount = Math.max(0, activeWebglCount - 1);
      if (webglAddons.get(terminal) === webgl) webglAddons.delete(terminal);
    }
    try {
      origDispose();
    } catch {
      // never activated (loadAddon threw) — nothing to tear down.
    }
  };
  webgl.onContextLoss(() => {
    webgl.dispose(); // reverts to DOM renderer, decrements activeWebglCount
    // A lost GL context leaves the canvas frozen on its last, half-erased
    // frame. The DOM renderer does not repaint the existing buffer on its
    // own, so an idle pane (e.g. Claude waiting at the prompt) stays garbled
    // until new output arrives. Force a full repaint. This fires on display
    // power cycles and output-device switches (monitor → laptop → monitor).
    try {
      terminal.refresh(0, terminal.rows - 1);
    } catch {
      // terminal already disposed — nothing to repaint.
    }
    // The GPU is typically back after such an event, so restore the WebGL
    // renderer rather than leaving the pane on the slower DOM renderer, unless
    // the pane gave its context back in the meantime.
    setTimeout(() => {
      if (webglWanted.has(terminal)) attachWebglRenderer(terminal);
    }, 100);
  });
  try {
    terminal.loadAddon(webgl);
    webglAddons.set(terminal, webgl);
  } catch {
    // The count went up before loadAddon; without this a host where context
    // creation always fails (RDP without GPU) leaks one slot per attempt and
    // stops trying WebGL for good after eight.
    webgl.dispose();
  }
}

/**
 * Give a terminal's WebGL context back; it renders with the DOM renderer
 * until attachWebglRenderer is called again. Scrollback and screen are
 * untouched: only the GPU side goes.
 */
export function detachWebglRenderer(terminal: Terminal): void {
  webglWanted.delete(terminal);
  webglAddons.get(terminal)?.dispose();
}
