import { describe, it, expect, afterEach } from 'vitest';
import { render, cleanup, fireEvent } from '@testing-library/svelte';
import AskUserDialog from './AskUserDialog.svelte';

afterEach(cleanup);

/** The answers given when key is pressed in a dialog with these options. */
async function answers(key: string, options: string[]) {
  const { component } = render(AskUserDialog, { props: { visible: true, sessionId: 'h1:1', question: '?', options } });
  const got: string[] = [];
  (component as any).$on('answer', (e: CustomEvent<{ answer: string }>) => got.push(e.detail.answer));
  await fireEvent.keyDown(window, { key });
  return got;
}

describe('AskUserDialog quick answers', () => {
  it.each([
    ['y', ['y', 'n'], ['y']],
    ['Y', ['y', 'n'], ['y']], // Caps Lock
    ['N', ['y', 'n'], ['n']],
    ['Y', ['y', 'Y'], ['Y']],
    ['x', ['y', 'n'], []],
    ['y', ['yes', 'no'], []],
  ])('%s with %j answers %j', async (key, options, expected) => {
    expect(await answers(key, options)).toEqual(expected);
  });
});
