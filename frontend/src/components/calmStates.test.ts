import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest';
import { render, cleanup } from '@testing-library/svelte';

const gpu = vi.hoisted(() => ({ usable: true }));
vi.mock('../lib/gpu', () => ({
  gpuKind: () => (gpu.usable ? 'hardware' : 'software'),
  noUsableGpu: () => !gpu.usable,
}));

import StatusGlyph from './StatusGlyph.svelte';
import PaneTitlebar from './PaneTitlebar.svelte';
import TerminalPane from './TerminalPane.svelte';
import type { Pane } from '../stores/tabs';

function pane(activity: Pane['activity']): Pane {
  return {
    id: 'pane-1', sessionId: 'h1:42', name: 'Claude', mode: 'claude', model: '', focused: false, activity,
    cost: '', running: true, maximized: false, issueNumber: null, issueTitle: '', issueBranch: '',
    worktreePath: '', branch: '', targetBranch: '', zoomDelta: 0, background: false,
    display: 'terminal', conversationId: '', claudeSessionId: '', mcpProfile: '', autoName: '', sessionName: '',
    oscTitle: '', autoNameSource: '', userRenamed: false, finishPhase: '', activitySince: 0,
  };
}

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} });
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('with a usable GPU', () => {
  beforeEach(() => { gpu.usable = true; });

  it('keeps the spinner and the waiting pulse', () => {
    const glyph = render(StatusGlyph, { props: { kind: 'working' } }).container.querySelector('svg')!;
    expect(glyph.classList.contains('spin')).toBe(true);
    expect(glyph.querySelector('circle')).toBeNull();

    const { container } = render(TerminalPane, { props: { pane: pane('waitingPermission'), active: false } });
    expect(container.querySelector('.terminal-pane.activity-waiting')!.classList.contains('calm')).toBe(false);
    expect(container.querySelector('.titlebar-waiting-permission')!.classList.contains('calm')).toBe(false);
  });
});

describe('without a usable GPU', () => {
  beforeEach(() => { gpu.usable = false; });

  it('draws work as a still ring with a core', () => {
    const glyph = render(StatusGlyph, { props: { kind: 'working' } }).container.querySelector('svg')!;
    expect(glyph.classList.contains('spin')).toBe(false);
    expect(glyph.querySelector('circle')).not.toBeNull();
  });

  it('marks a waiting pane without the pulse', () => {
    for (const state of ['waitingPermission', 'waitingAnswer'] as const) {
      const { container } = render(TerminalPane, { props: { pane: pane(state), active: false } });
      expect(container.querySelector('.terminal-pane.activity-waiting')!.classList.contains('calm')).toBe(true);
      expect(container.querySelector('.pane-titlebar')!.classList.contains('calm')).toBe(true);
      cleanup();
    }
  });

  it('keeps waiting apart from working', () => {
    const shape = (kind: 'working' | 'permission' | 'question' | 'quiet') =>
      render(StatusGlyph, { props: { kind } }).container.querySelector('svg')!.innerHTML;
    expect(new Set([shape('working'), shape('permission'), shape('question'), shape('quiet')]).size).toBe(4);

    const { container } = render(PaneTitlebar, { props: { pane: pane('active') } });
    expect(container.querySelector('.titlebar-waiting-permission, .titlebar-waiting-answer')).toBeNull();
  });
});
