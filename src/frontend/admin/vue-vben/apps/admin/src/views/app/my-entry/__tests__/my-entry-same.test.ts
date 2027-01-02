// 后台存的写法和本人填的可能不同，内容一样就不能当成有人改过。
import { expect, it } from 'vitest';

import { sameEntry } from '../same';

it.each([
  ['phone', '+8613900000079', '13900000079'],
  ['phone', '+8613900000079', '139-0000 0079'],
  ['phone', '+8613900000079', '+8613900000079'],
  ['phone', '+85251234567', '51234567'],
  ['bank.number', '000012345757', '0000 1234 5757'],
  ['identity.number', '99000020000229080X', '99000020000229080x'],
  ['name', '虚构甲', ' 虚构甲 '],
])('%s 只是写法不同算一样', (key, saved, typed) => {
  expect(sameEntry(key, saved, typed)).toBe(true);
});

it.each([
  ['phone', '+8613900000079', '3900000079'],
  ['phone', '+8613900000079', '13900000078'],
  ['phone', undefined, '13900000079'],
  ['bank.number', '000012345757', '12345757'],
  ['name', '虚构甲', '虚构乙'],
  ['identity.kind', 'CN_ID', 'PASSPORT'],
])('%s 内容不同不能算一样', (key, saved, typed) => {
  expect(sameEntry(key, saved, typed)).toBe(false);
});
