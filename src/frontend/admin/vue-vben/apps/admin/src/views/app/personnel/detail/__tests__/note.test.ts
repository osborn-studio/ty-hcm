// 备注单独管理草稿、确认清空和并发对照。
import { expect, it } from 'vitest';

import { noteEditor } from '../note';

// 以 Unicode 字符计数，不能截断最后一字。
it('允许 500 字，超长禁止提交，取消只撤销编辑', () => {
  const original = { note: '可排早班', noteVersion: '0002', salary: '1.00' };
  const editor = noteEditor(original);
  editor.draft = `${'甲'.repeat(499)}🌷`;
  expect(editor.request(false)).toMatchObject({
    expectedVersion: '0002',
    updateMask: 'note',
    note: editor.draft,
  });
  editor.draft += '乙';
  expect(() => editor.request(false)).toThrow();
  editor.cancel();
  expect(editor.draft).toBe('可排早班');
  expect(original.salary).toBe('1.00');
});

// 显式清空与未改区分。
it('清空必须再次确认，没有变动不可保存', () => {
  const editor = noteEditor({ note: '可排早班', noteVersion: '1' });
  expect(() => editor.request(false)).toThrow();
  editor.draft = '';
  expect(() => editor.request(false)).toThrow();
  expect(editor.request(true)).toMatchObject({
    clear: true,
    confirm: true,
    note: '',
    expectedVersion: '1',
  });
});

// 拒绝静默覆盖新版本，保留左右两份原文。
it('冲突后保留草稿并阻止直接保存，选用新版本后才可重试', () => {
  const editor = noteEditor({ note: '旧备注', noteVersion: '1' });
  editor.draft = '本次备注';
  editor.conflict({ note: '最新备注', noteVersion: '2' });
  expect(editor.comparison).toEqual({ before: '最新备注', after: '本次备注' });
  expect(() => editor.request(false)).toThrow();
  editor.keepDraft();
  expect(editor.request(false)).toMatchObject({
    expectedVersion: '2',
    note: '本次备注',
  });
  editor.cancel();
  expect(editor.draft).toBe('最新备注');
});

// 丢失响应不能直接重办，回读不同备注视为需要核对而非自动成功。
it('只允许依据新版本和完全相同的原文确认保存结果', async () => {
  const { noteResult } = await import('../note');
  const input = { expectedVersion: '0002', note: '已核对' };
  expect(noteResult(input, { noteVersion: '0002', note: '已核对' })).toEqual({
    done: false,
  });
  expect(noteResult(input, { noteVersion: '0003', note: '别人写的' })).toEqual({
    done: false,
  });
  expect(noteResult(input, { noteVersion: '0003', note: '已核对' })).toEqual({
    done: true,
    value: { version: '0003' },
  });
});
