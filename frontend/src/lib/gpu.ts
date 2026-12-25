/**
 * What draws WebGL in this window.
 *
 * - hardware: a real GPU.
 * - software: WebGL works, but the CPU does the drawing (WARP, SwiftShader).
 *   Typical for an RDP server or a VM without a GPU.
 * - none: no WebGL at all.
 */
export type GpuKind = 'hardware' | 'software' | 'none';

let detected: GpuKind | null = null;

/** The answer for this window, probed once on first use and then kept. */
export function gpuKind(): GpuKind {
  detected ??= probe();
  return detected;
}

/** No usable GPU: every animated frame is drawn by the CPU. */
export function noUsableGpu(): boolean {
  return gpuKind() !== 'hardware';
}

function probe(): GpuKind {
  // The browser refuses the first request when it would draw in software. Only
  // the second one tells that apart from a window without any WebGL.
  if (contextWorks(true)) return 'hardware';
  return contextWorks(false) ? 'software' : 'none';
}

function contextWorks(failIfMajorPerformanceCaveat: boolean): boolean {
  try {
    const gl = document.createElement('canvas').getContext('webgl2', { failIfMajorPerformanceCaveat });
    if (!gl) return false;
    // Contexts are scarce; give this one back now instead of at the next GC.
    gl.getExtension('WEBGL_lose_context')?.loseContext();
    return true;
  } catch {
    return false;
  }
}
