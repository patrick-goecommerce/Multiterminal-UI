import { describe, it, expect, vi, beforeEach } from 'vitest';

const gpu = vi.hoisted(() => ({ kind: 'software' as string }));
vi.mock('./gpu', () => ({ gpuKind: () => gpu.kind, noUsableGpu: () => gpu.kind !== 'hardware' }));
vi.mock('@xterm/addon-webgl', () => ({
  WebglAddon: class {
    onContextLoss() {}
    dispose() {}
  },
}));

import { attachWebglRenderer, detachWebglRenderer, webglContextCount } from './terminal';

const fakeTerminal = () => ({ rows: 40, refresh: vi.fn(), loadAddon: vi.fn() }) as any;

describe('attachWebglRenderer and the GPU', () => {
  beforeEach(() => { gpu.kind = 'software'; });

  it('leaves the DOM renderer in place when WebGL would be drawn by the CPU', () => {
    const t = fakeTerminal();
    attachWebglRenderer(t);
    expect(t.loadAddon).not.toHaveBeenCalled();
    expect(webglContextCount()).toBe(0);
  });

  it('uses WebGL on a real GPU', () => {
    gpu.kind = 'hardware';
    const t = fakeTerminal();
    attachWebglRenderer(t);
    expect(t.loadAddon).toHaveBeenCalledTimes(1);
    expect(webglContextCount()).toBe(1);
    detachWebglRenderer(t);
  });
});
