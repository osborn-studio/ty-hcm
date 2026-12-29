// 拖放上传仍使用公共分块任务，不向页面暴露文件名。
import { expect, it, vi } from 'vitest';

import { useEntryDrop } from '../drop';

const calls = vi.hoisted(() => ({ cancel: vi.fn(), resume: vi.fn() }));
vi.mock('#/api', () => ({
  materialUpload: (_file: File, send: (part: object) => unknown) => ({
    cancel: calls.cancel,
    resume: () => calls.resume(send),
  }),
  personnelMessage: () => '重新选择',
}));

it('先选类别再上传，未授权不能传，归单后不保留文件或进度', async () => {
  const send = vi.fn().mockResolvedValue({ assetId: '1' });
  const drop = useEntryDrop(send, () => ['ID_FRONT']);
  drop.select(new File(['虚构内容'], '禁止显示.jpg'));
  expect(send).not.toHaveBeenCalled();
  expect(drop.selected.value).toBe(true);
  await drop.upload('BANK_CARD');
  expect(send).not.toHaveBeenCalled();
  calls.resume.mockImplementationOnce(async (next) => {
    await next({ phase: 'PART', size: '81920', ordinal: 1 });
    expect(drop.percent.value).toBe(50);
    return next({ phase: 'ATTACH' });
  });
  await drop.upload('ID_FRONT');
  expect(send.mock.lastCall?.[0]).toBe('ID_FRONT');
  expect(drop.selected.value).toBe(false);
  expect(drop.percent.value).toBe(0);
});

it('取消时释放在途任务和选中文件，迟到回执不再展示', async () => {
  let finish: (value: object) => void = () => {};
  calls.resume.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      }),
  );
  const drop = useEntryDrop(vi.fn(), () => ['ID_BOTH']);
  drop.select(new File(['虚构内容'], '已取消.jpg'));
  const result = drop.upload('ID_BOTH');
  drop.clear();
  finish({ assetId: '02' });
  expect(await result).toBeUndefined();
  expect(calls.cancel).toHaveBeenCalled();
  expect(drop.selected.value).toBe(false);
});
