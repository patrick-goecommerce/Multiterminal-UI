export interface ShortcutCallbacks {
  onNewPane: () => void;
  onNewTab: () => void;
  onCloseTab: () => void;
  onToggleSidebar: () => void;
  onToggleMaximize: () => void;
  onFocusPane: (index: number) => void;
  onOpenIssues: () => void;
  canAddPane: () => boolean;
  onToggleDashboard?: () => void;
  onOpenSkills?: () => void;
  onNextWaiting?: () => void;
  onBackFromWaiting?: () => void;
}

/**
 * The key of a Ctrl shortcut: the letter in lower case, in upper case with
 * Shift, whatever Caps Lock says. e.key alone turns Ctrl+V into "V" while Caps
 * Lock is on, and the shortcut does nothing.
 */
export function shortcutKey(e: KeyboardEvent): string {
  if (!/^[a-z]$/i.test(e.key)) return e.key;
  return e.shiftKey ? e.key.toUpperCase() : e.key.toLowerCase();
}

/** Create a global keydown handler for the application shortcuts. */
export function createGlobalKeyHandler(cb: ShortcutCallbacks): (e: KeyboardEvent) => void {
  return (e: KeyboardEvent) => {
    if (!e.ctrlKey) return;
    const key = shortcutKey(e);

    if (key === 'H') {
      e.preventDefault();
      cb.onToggleDashboard?.();
      return;
    }

    if (key === 'J') {
      e.preventDefault();
      cb.onNextWaiting?.();
      return;
    }

    if (key === 'K') {
      e.preventDefault();
      cb.onBackFromWaiting?.();
      return;
    }

    if (key === 'S') {
      e.preventDefault();
      cb.onOpenSkills?.();
      return;
    }

    switch (key) {
      case 'n':
        e.preventDefault();
        if (cb.canAddPane()) cb.onNewPane();
        return;
      case 't':
        e.preventDefault();
        cb.onNewTab();
        return;
      case 'w':
        e.preventDefault();
        cb.onCloseTab();
        return;
      case 'b':
        e.preventDefault();
        cb.onToggleSidebar();
        return;
      case 'z':
        e.preventDefault();
        cb.onToggleMaximize();
        return;
      case 'i':
        e.preventDefault();
        cb.onOpenIssues();
        return;
      case 'f':
        return; // let terminal pane handle search
    }

    // Ctrl+1-9 → focus pane by index
    if (e.key >= '1' && e.key <= '9') {
      e.preventDefault();
      cb.onFocusPane(parseInt(e.key) - 1);
    }
  };
}
