import { describe, it, expect, vi } from 'vitest';
import { createGlobalKeyHandler, type ShortcutCallbacks } from './shortcuts';

function callbacks(): ShortcutCallbacks {
  return {
    onNewPane: vi.fn(), onNewTab: vi.fn(), onCloseTab: vi.fn(), onToggleSidebar: vi.fn(),
    onToggleMaximize: vi.fn(), onFocusPane: vi.fn(), onOpenIssues: vi.fn(),
    canAddPane: () => true, onNextWaiting: vi.fn(), onBackFromWaiting: vi.fn(),
  };
}

describe('Ctrl+Shift+K', () => {
  it('goes back to where the walk through waiting panes started', () => {
    const cb = callbacks();
    createGlobalKeyHandler(cb)(new KeyboardEvent('keydown', { key: 'K', ctrlKey: true, shiftKey: true }));
    expect(cb.onBackFromWaiting).toHaveBeenCalledTimes(1);
    expect(cb.onNextWaiting).not.toHaveBeenCalled();
  });
});

describe('Ctrl+Shift+J', () => {
  it('jumps to the next waiting pane', () => {
    const cb = callbacks();
    const e = new KeyboardEvent('keydown', { key: 'J', ctrlKey: true, shiftKey: true });
    createGlobalKeyHandler(cb)(e);
    expect(cb.onNextWaiting).toHaveBeenCalledTimes(1);
  });

  // Plain Ctrl+J is a newline in the terminal (Claude Code uses it).
  it('leaves plain Ctrl+J alone', () => {
    const cb = callbacks();
    createGlobalKeyHandler(cb)(new KeyboardEvent('keydown', { key: 'j', ctrlKey: true }));
    expect(cb.onNextWaiting).not.toHaveBeenCalled();
  });
});

// Caps Lock turns the letter an event reports around: Ctrl+T arrives as "T",
// Ctrl+Shift+H as "h".
describe('Caps Lock', () => {
  const capsKey = (letter: string, shiftKey: boolean) => new KeyboardEvent('keydown', {
    key: shiftKey ? letter.toLowerCase() : letter.toUpperCase(), ctrlKey: true, shiftKey, modifierCapsLock: true, cancelable: true,
  });

  it.each([
    ['n', false, 'onNewPane'], ['t', false, 'onNewTab'], ['w', false, 'onCloseTab'], ['b', false, 'onToggleSidebar'],
    ['z', false, 'onToggleMaximize'], ['i', false, 'onOpenIssues'], ['h', true, 'onToggleDashboard'],
    ['s', true, 'onOpenSkills'], ['j', true, 'onNextWaiting'], ['k', true, 'onBackFromWaiting'],
  ] as const)('does not change what Ctrl+%s (Shift: %s) does', (letter, shift, name) => {
    const cb = { ...callbacks(), onToggleDashboard: vi.fn(), onOpenSkills: vi.fn() };
    const e = capsKey(letter, shift);
    createGlobalKeyHandler(cb)(e);
    expect(cb[name]).toHaveBeenCalledTimes(1);
    expect(e.defaultPrevented).toBe(true);
  });

  it.each(['n', 't', 'w', 'b', 'z', 'i'])('does not turn Ctrl+Shift+%s into the shortcut without Shift', (letter) => {
    const cb = callbacks();
    createGlobalKeyHandler(cb)(capsKey(letter, true));
    for (const fn of Object.values(cb)) if (vi.isMockFunction(fn)) expect(fn).not.toHaveBeenCalled();
  });
});
