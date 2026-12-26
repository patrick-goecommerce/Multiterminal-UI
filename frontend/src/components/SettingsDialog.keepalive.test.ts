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

function open(value: unknown) {
  config.update((c) => ({ ...c, keep_alive: value } as any));
  return render(SettingsDialog, { props: { visible: true } });
}

function group(container: HTMLElement): HTMLElement {
  const g = Array.from(container.querySelectorAll('.setting-group')).find((el) =>
    el.querySelector('.setting-label')?.textContent?.includes('Keep-Alive'));
  if (!g) throw new Error('keep-alive section not rendered');
  return g as HTMLElement;
}
const toggle = (c: HTMLElement) => group(c).querySelector('.toggle-btn') as HTMLButtonElement;

describe('SettingsDialog — keep-alive', () => {
  it.each([
    ['unset', { enabled: null, interval_minutes: 90, message: 'Hey' }, false],
    ['false', { enabled: false, interval_minutes: 90, message: 'Hey' }, false],
    ['true', { enabled: true, interval_minutes: 90, message: 'Hey' }, true],
  ])('shows the effective value when %s, and saves it unchanged', async (_name, value, on) => {
    const { container, getByText } = open(value);
    expect(toggle(container).className.includes('toggle-on')).toBe(on);
    await fireEvent.click(getByText('Speichern'));
    expect(saveConfig.mock.calls[0][0].keep_alive).toEqual({ enabled: on, interval_minutes: 90, message: 'Hey' });
  });

  it('is off when the section is missing', async () => {
    const { container, getByText } = open(undefined);
    expect(toggle(container).className).not.toContain('toggle-on');
    await fireEvent.click(getByText('Speichern'));
    expect(saveConfig.mock.calls[0][0].keep_alive).toEqual({ enabled: false, interval_minutes: 60, message: 'Hi!' });
  });

  it('can be switched on, with interval and message', async () => {
    const { container, getByText } = open({ enabled: false, interval_minutes: 60, message: 'Hi!' });
    await fireEvent.click(toggle(container));
    await fireEvent.input(container.querySelector('#keepalive-interval')!, { target: { value: '120' } });
    await fireEvent.input(container.querySelector('#keepalive-message')!, { target: { value: 'Moin' } });
    await fireEvent.click(getByText('Speichern'));
    expect(saveConfig.mock.calls[0][0].keep_alive).toEqual({ enabled: true, interval_minutes: 120, message: 'Moin' });
  });

  it('says that it uses quota', () => {
    const { container } = open({ enabled: false, interval_minutes: 60, message: 'Hi!' });
    expect(group(container).textContent).toContain('Kontingent');
  });
});
