// 只用内存合成的文件头，不把照片写入存储或网址。
import { expect, it, vi } from 'vitest';

import { clearPersonnel } from '../../../stores/personnel';
import { materialUpload } from '../personnel-material';

// 模拟一个两块文件，第二块丢失一次回执。
function fixture() {
  const bytes = new Uint8Array(40_961);
  bytes.set([137, 80, 78, 71, 13, 10, 26, 10]);
  const file = new File([bytes], '虚构.png', { type: 'image/png' });
  const send = vi
    .fn()
    .mockResolvedValue({ assetId: '0007' })
    .mockResolvedValueOnce({})
    .mockResolvedValueOnce({})
    .mockRejectedValueOnce(new Error('中断'));
  return { file, send };
}

// 重试保留原始字节摘要，不重复投递成功分块。
it('从中断处分块续传并归单', async () => {
  const { file, send } = fixture();
  const task = materialUpload(file, send);
  await expect(task.resume()).rejects.toThrow('中断');
  await expect(task.resume()).resolves.toEqual({ assetId: '0007' });
  const sent = send.mock.calls.map(([row]) => row);
  checkSequence(sent);
  // 第二块摘要与内容原样重发。
  expect(sent[2]).toEqual(sent[3]);
  expect(sent[3].ordinal).toBe(2);
  expect(sent[3].partDigest).toMatch(/^[0-9a-f]{64}$/);
  expect(sent[4]).toMatchObject({
    size: '40961',
    extension: 'png',
    requestId: sent[0].requestId,
    digest: sent[0].digest,
  });
  expect(JSON.stringify(sent)).not.toContain('虚构');
});

// 检查传输次序与首块原始大小。
function checkSequence(
  sent: { content: string; ordinal: number; phase: string }[],
) {
  expect(sent.map((row) => row.phase)).toEqual([
    'BEGIN',
    'PART',
    'PART',
    'PART',
    'ATTACH',
  ]);
  expect(sent[1]?.ordinal).toBe(1);
  expect(atob(sent[1]?.content ?? '')).toHaveLength(40_960);
}

// 扩展名、声明类型和文件签名均须匹配。
it('拒绝超限、伪造和不支持的格式，全部在首次请求前', async () => {
  const send = vi.fn();
  const files = [
    new File([new Uint8Array(20 * 1024 * 1024 + 1)], '超限.png'),
    new File(['文本'], '伪造.jpg', { type: 'image/jpeg' }),
    new File(['%PDF-1.4'], '文件.exe'),
    new File(['%PDF-1.4'], '文件.pdf', { type: 'image/png' }),
  ];
  // 每个失败请求都应在浏览器本地结束。
  for (const file of files)
    await expect(materialUpload(file, send).resume()).rejects.toMatchObject({
      code: file === files[0] ? 413 : 400,
    });
  expect(send).not.toHaveBeenCalled();
});

// 中断后失权不允许继续上传。
it('失权后不得续传旧材料', async () => {
  const { file, send } = fixture();
  const task = materialUpload(file, send);
  await expect(task.resume()).rejects.toThrow('中断');
  clearPersonnel();
  await expect(task.resume()).rejects.toMatchObject({ name: 'AbortError' });
  expect(send).toHaveBeenCalledTimes(3);
});
