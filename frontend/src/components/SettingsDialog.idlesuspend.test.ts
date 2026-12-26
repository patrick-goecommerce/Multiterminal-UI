import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent, cleanup } from '@testing-library/svelte';
import SettingsDialog from './SettingsDialog.svelte';
import { config } from '../stores/config';

const { saveConfig } = vi.hoisted(() => ({ saveConfig: vi.fn().mockResolvedValue(undefined) }));

vi.mock('../../wailsjs/go/backend/App', () => ({
  SaveConfig: saveConfig,
  GetLogPath: vi.fn().mockResolvedValue(''),
  GetMCPServerPort: vi.fn().mockResolvedValue(0),
  UsesSessionDaemon: vi.fn().mockResolvedValue(false),
}));
vi.mock('../../wailsjs/runtime/runtime', () => ({ EventsOn: vi.fn(() => () => {}) }));

afterEach(() => {
  cleanup();
  saveConfig.mockClear();
});

function toggle(container: HTMLElement): HTMLButtonElement {
  const group = Array.from(container.querySelectorAll('.setting-group')).find((g) =>
    g.querySelector('.setting-label')?.textContent?.includes('Ruhende Panes schlafen legen'));
  const btn = group?.querySelector('.toggle-btn');
  if (!btn) throw new Error('idle-suspend toggle not rendered');
  return btn as HTMLButtonElement;
}

/** The switch has to show what the backend will actually do. */
describe('SettingsDialog — idle suspend', () => {
  it.each([
    ['unset', { enabled: null, timeout_minutes: 30 }, true],
    ['missing', undefined, true],
    ['false', { enabled: false, timeout_minutes: 30 }, false],
    ['true', { enabled: true, timeout_minutes: 30 }, true],
  ])('shows the effective value when %s, and saves it unchanged', async (_name, value, on) => {
    config.update((c) => ({ ...c, idle_suspend: value } as any));
    const { container, getByText } = render(SettingsDialog, { props: { visible: true } });

    expect(toggle(container).className.includes('toggle-on')).toBe(on);
    await fireEvent.click(getByText('Speichern'));
    expect(saveConfig.mock.calls[0][0].idle_suspend).toEqual({ enabled: on, timeout_minutes: 30 });
  });
});
