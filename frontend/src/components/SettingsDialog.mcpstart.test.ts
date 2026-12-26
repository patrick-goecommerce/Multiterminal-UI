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
    g.querySelector('.setting-label')?.textContent?.includes('MCP-Server bei Bedarf starten'));
  const btn = group?.querySelector('.toggle-btn');
  if (!btn) throw new Error('mcp start toggle not rendered');
  return btn as HTMLButtonElement;
}

describe('SettingsDialog: MCP servers on demand', () => {
  it('is on for a config that never chose, and stays that way', async () => {
    config.update((c) => ({ ...c, mcp_start: undefined } as any));
    const { container, getByText } = render(SettingsDialog, { props: { visible: true } });
    expect(toggle(container).className).toContain('toggle-on');
    await fireEvent.click(getByText('Speichern'));
    expect(saveConfig.mock.calls[0][0].mcp_start).toEqual({ always_eager: false, eager_servers: [] });
  });

  it('saves the switch', async () => {
    config.update((c) => ({ ...c, mcp_start: { always_eager: false, eager_servers: ['a'] } }));
    const { container, getByText } = render(SettingsDialog, { props: { visible: true } });
    await fireEvent.click(toggle(container));
    expect(toggle(container).className).not.toContain('toggle-on');
    await fireEvent.click(getByText('Speichern'));
    expect(saveConfig.mock.calls[0][0].mcp_start).toEqual({ always_eager: true, eager_servers: ['a'] });
  });

  it('saves the names typed into the field', async () => {
    config.update((c) => ({ ...c, mcp_start: { always_eager: false, eager_servers: [] } }));
    const { container, getByText } = render(SettingsDialog, { props: { visible: true } });
    await fireEvent.input(container.querySelector('#mcp-eager')!, { target: { value: ' playwright, , n8n ' } });
    await fireEvent.click(getByText('Speichern'));
    expect(saveConfig.mock.calls[0][0].mcp_start.eager_servers).toEqual(['playwright', 'n8n']);
  });
});
