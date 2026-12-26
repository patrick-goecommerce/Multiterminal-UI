import { describe, it, expect, vi } from 'vitest';
import { Terminal } from '@xterm/xterm';
import { playReplay, InputGate, type ReplaySegment } from './terminal-rebuild';
import fixture from './testdata/replay.json';

// The fixture comes from the host's own ring (internal/hub/replay_fixture_test.go).
const cases = fixture as Array<{ name: string; stream: ReplaySegment[]; replay: { segments: ReplaySegment[] } }>;
const decode = (b64: string) => Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
const newTerminal = () => new Terminal({ allowProposedApi: true, scrollback: 5000, cols: 80, rows: 24 });

/** Everything the program can tell apart, plus what the person sees. */
function state(t: Terminal) {
  const lines = (b: any) => Array.from({ length: b.length }, (_, i) => b.getLine(i)!.translateToString(true));
  const core = (t as any)._core;
  const a = t.buffer.active;
  return {
    modes: { ...t.modes },
    mouse: [core.coreMouseService.activeProtocol, core.coreMouseService.activeEncoding],
    cursorHidden: core.coreService.isCursorHidden,
    cursorStyle: [core.coreService.decPrivateModes.cursorStyle, core.coreService.decPrivateModes.cursorBlink],
    buffer: a.type, cursor: [a.cursorX, a.cursorY],
    screen: lines(a).slice(-t.rows),
    size: [t.rows, t.cols],
  };
}

describe.each(cases)('replay: $name', ({ stream, replay }) => {
  it('ends in the state of a terminal that saw the whole stream', async () => {
    const original = newTerminal();
    const rebuilt = newTerminal();
    await playReplay(original, stream, decode);
    await playReplay(rebuilt, replay.segments, decode);
    expect(state(rebuilt)).toEqual(state(original));
  });
});

it('keeps the scrollback from before the oldest byte the host still has', async () => {
  const t = newTerminal();
  await playReplay(t, cases[0].replay.segments, decode);
  const b = t.buffer.normal;
  const all = Array.from({ length: b.length }, (_, i) => b.getLine(i)!.translateToString(true)).join('\n');
  for (const step of ['● Schritt 0 ', '● Schritt 60 ', '● Schritt 119 ']) expect(all).toContain(step);
});

it('does not run old clipboard writes again, and later ones work', async () => {
  const t = newTerminal();
  const written = vi.fn(() => true);
  t.parser.registerOscHandler(52, written);
  await playReplay(t, cases[0].replay.segments, decode);
  expect(written).not.toHaveBeenCalled();
  await new Promise<void>((r) => t.write('\x1b]52;c;bmV1\x07', r));
  expect(written).toHaveBeenCalledTimes(1);
});

it('InputGate holds input in order and lets it through once open', () => {
  const gate = new InputGate();
  const seen: number[] = [];
  gate.run(() => seen.push(1));
  gate.close();
  gate.close();
  gate.run(() => seen.push(2));
  gate.run(() => seen.push(3));
  expect(seen).toEqual([1]);
  gate.open();
  gate.run(() => seen.push(4));
  expect(seen).toEqual([1, 2, 3, 4]);
});
