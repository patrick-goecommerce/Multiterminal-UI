import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { browserOpenURL } = vi.hoisted(() => ({ browserOpenURL: vi.fn() }));
vi.mock('../../wailsjs/runtime/runtime', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  BrowserOpenURL: browserOpenURL,
}));

import { createTerminal, type TerminalInstance } from './terminal';

interface ProvidedLink {
  text: string;
  activate(event: MouseEvent, text: string): void;
}
interface LinkProvider {
  provideLinks(y: number, callback: (links: ProvidedLink[] | undefined) => void): void;
}

let instance: TerminalInstance;
let windowOpen: ReturnType<typeof vi.spyOn>;
let confirmDialog: ReturnType<typeof vi.fn>;

beforeEach(() => {
  browserOpenURL.mockClear();
  // xterm's built-in handler asks via confirm() and then calls window.open().
  // Answer "yes" so a regression shows up as the popup it causes in WebView2.
  confirmDialog = vi.fn(() => true);
  vi.stubGlobal('confirm', confirmDialog);
  windowOpen = vi.spyOn(window, 'open').mockReturnValue(null);
  instance = createTerminal('dark', vi.fn());
});

afterEach(() => {
  instance.dispose();
  windowOpen.mockRestore();
  vi.unstubAllGlobals();
});

/** Print an OSC 8 hyperlink and return what xterm's own link provider offers. */
async function osc8Links(uri: string): Promise<ProvidedLink[]> {
  const { terminal } = instance;
  await new Promise<void>((done) =>
    terminal.write(`\x1b]8;;${uri}\x1b\\label\x1b]8;;\x1b\\ rest`, done),
  );
  // The OSC provider is internal to xterm and always registered first.
  const providers: LinkProvider[] = (terminal as any)._core._linkProviderService.linkProviders;
  return new Promise((resolve) => providers[0].provideLinks(1, (links) => resolve(links ?? [])));
}

describe('OSC 8 hyperlinks', () => {
  it('open in the OS default browser, not in a WebView popup', async () => {
    const [link] = await osc8Links('https://example.com/osc8');
    expect(link.text).toBe('https://example.com/osc8');

    link.activate(new MouseEvent('mouseup'), link.text);

    expect(browserOpenURL).toHaveBeenCalledWith('https://example.com/osc8');
    expect(windowOpen).not.toHaveBeenCalled();
    expect(confirmDialog).not.toHaveBeenCalled();
  });

  it.each(['javascript:alert(1)', 'file:///C:/secret.txt'])('never open %s', async (uri) => {
    for (const link of await osc8Links(uri)) link.activate(new MouseEvent('mouseup'), link.text);
    instance.terminal.options.linkHandler?.activate(new MouseEvent('mouseup'), uri, {} as never);

    expect(browserOpenURL).not.toHaveBeenCalled();
    expect(windowOpen).not.toHaveBeenCalled();
  });
});
