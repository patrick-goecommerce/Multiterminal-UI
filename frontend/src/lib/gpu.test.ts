import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest';

type Request = { failIfMajorPerformanceCaveat: boolean };
const loseContext = vi.fn();

function browser(answer: (caveat: boolean) => boolean) {
  return vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(((_t: string, o: Request) =>
    answer(o.failIfMajorPerformanceCaveat) ? { getExtension: () => ({ loseContext }) } : null) as any);
}

beforeEach(() => {
  vi.resetModules();
  loseContext.mockClear();
});
afterEach(() => vi.restoreAllMocks());

describe('gpuKind', () => {
  it('is hardware when the browser grants a context without a caveat', async () => {
    browser(() => true);
    const { gpuKind, noUsableGpu } = await import('./gpu');
    expect(gpuKind()).toBe('hardware');
    expect(noUsableGpu()).toBe(false);
  });

  it('is software when only a request that accepts the caveat succeeds', async () => {
    browser((caveat) => !caveat);
    const { gpuKind, noUsableGpu } = await import('./gpu');
    expect(gpuKind()).toBe('software');
    expect(noUsableGpu()).toBe(true);
  });

  it('is none without WebGL, also when asking throws', async () => {
    browser(() => { throw new Error('blocked'); });
    const { gpuKind, noUsableGpu } = await import('./gpu');
    expect(gpuKind()).toBe('none');
    expect(noUsableGpu()).toBe(true);
  });

  it('asks once per window and gives its context back', async () => {
    const getContext = browser(() => true);
    const { gpuKind } = await import('./gpu');
    for (let i = 0; i < 20; i++) gpuKind();
    expect(getContext).toHaveBeenCalledTimes(1);
    expect(loseContext).toHaveBeenCalledTimes(1);
  });
});
