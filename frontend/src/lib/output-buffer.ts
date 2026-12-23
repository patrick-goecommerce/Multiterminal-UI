// When a run of unpacked chunks becomes one block (see PendingOutput).
const PACK_COUNT = 256;
const PACK_BYTES = 32 * 1024;

/**
 * Bounded FIFO for raw PTY bytes waiting to be handed to xterm.js.
 *
 * The bound is necessary because a pane in a background tab does not drain at
 * all — without it, a busy session piles up hundreds of MB that then block the
 * JS thread the moment its tab is opened.
 *
 * What the bound must never do is trim the *oldest* chunks and keep the rest.
 * That leaves a hole in the middle of a VT100 stream: escape sequences get cut
 * in half, whole runs of text vanish, and since full-screen apps only repaint
 * the regions they changed, the pane stays garbled for good (#157). So an
 * overflow drops the entire backlog and reports it, letting the caller resync
 * the terminal from a full repaint instead.
 *
 * Small chunks are packed into blocks once a run of them piles up. A pane
 * nobody looks at receives a spinner frame of some 100 bytes several times a
 * second, and every Uint8Array carries several hundred bytes of its own: the
 * bound counts payload, so a backlog within it took several times its size.
 * A block is made of whole chunks, because the caller wraps each drained
 * buffer in escape sequences of its own and must not cut one in half.
 */
export class PendingOutput {
  private chunks: Uint8Array[] = [];
  private bytes = 0;
  // chunks[tail..] is the run of chunks not packed yet, tailBytes its size.
  private tail = 0;
  private tailBytes = 0;

  constructor(private readonly maxBytes: number) {}

  /** Bytes currently buffered. */
  get byteLength(): number {
    return this.bytes;
  }

  get isEmpty(): boolean {
    return this.chunks.length === 0;
  }

  /**
   * Append a chunk. Returns true when the backlog overflowed and was dropped
   * wholesale — the caller must then resynchronise the terminal rather than
   * carry on writing.
   */
  push(chunk: Uint8Array): boolean {
    if (this.chunks.length - this.tail >= PACK_COUNT || this.tailBytes + chunk.length > PACK_BYTES) {
      this.packTail();
    }
    this.chunks.push(chunk);
    this.bytes += chunk.length;
    this.tailBytes += chunk.length;
    if (this.bytes > this.maxBytes) {
      this.clear();
      return true;
    }
    return false;
  }

  /**
   * Hand over up to maxBytes as one contiguous buffer, or null when empty.
   * The first chunk is always taken, so a chunk larger than the limit cannot
   * stall the pane forever.
   */
  drain(maxBytes: number): Uint8Array | null {
    if (this.chunks.length === 0) return null;

    let total = 0;
    let i = 0;
    while (i < this.chunks.length) {
      if (i > 0 && total + this.chunks[i].length > maxBytes) break;
      total += this.chunks[i].length;
      i++;
    }

    const taken = this.chunks.splice(0, i);
    this.bytes -= total;
    for (let k = this.tail; k < taken.length; k++) this.tailBytes -= taken[k].length;
    this.tail = Math.max(0, this.tail - i);
    return concat(taken, total);
  }

  clear(): void {
    this.chunks = [];
    this.bytes = 0;
    this.tail = 0;
    this.tailBytes = 0;
  }

  /** Buffers held right now, for tests: the overhead grows with this. */
  get chunkCount(): number {
    return this.chunks.length;
  }

  /** Replace the unpacked run at the end by one block and start a new run. */
  private packTail(): void {
    const run = this.chunks.splice(this.tail);
    if (run.length > 0) this.chunks.push(concat(run, this.tailBytes));
    this.tail = this.chunks.length;
    this.tailBytes = 0;
  }
}

function concat(chunks: Uint8Array[], total: number): Uint8Array {
  if (chunks.length === 1) return chunks[0];
  const merged = new Uint8Array(total);
  let offset = 0;
  for (const chunk of chunks) {
    merged.set(chunk, offset);
    offset += chunk.length;
  }
  return merged;
}
