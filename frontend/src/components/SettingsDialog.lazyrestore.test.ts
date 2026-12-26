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

afterEach(() => { cleanup(); saveConfig.mockClear(); });

describe('SettingsDialog — lazy restore', () => {
  it.each([[undefined, true], [null, true], [true, true], [false, false]])('%s shows as %s and toggles', async (value, on) => {
    config.update((c) => ({ ...c, lazy_restore: value } as any));
    const { getByLabelText, getByText } = render(SettingsDialog, { props: { visible: true } });
    const btn = getByLabelText('Panes erst beim Öffnen des Tabs starten');
    expect(btn.className.includes('toggle-on')).toBe(on);
    await fireEvent.click(btn);
    await fireEvent.click(getByText('Speichern'));
    expect(saveConfig.mock.calls[0][0].lazy_restore).toBe(!on);
  });
});
