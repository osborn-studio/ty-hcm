// 断网时要分清：只是没读到，还是提交过、结果要核对。
import { beforeEach, expect, it, vi } from 'vitest';

import { useEntryApproval } from './verify/approval';
import { useVerification } from './verify/workflow';

const port = vi.hoisted(() => ({
  change: vi.fn(),
  preview: vi.fn(),
  read: vi.fn(),
}));
// 提示直接返回说法的键名，命令不重试。
vi.mock('#/api', () => ({
  personnelCommand: (send: (input: object) => unknown) => send,
  personnelFailure: () => 'network',
  personnelMessage: (_error: unknown, silent = 'unknown') => silent,
  usePersonnel: () => ({
    approval: {
      ChangePersonnelApproval: port.change,
      PreviewPersonnelApproval: port.preview,
    },
    verify: { ReadEntryVerification: port.read },
  }),
}));
const target = {
  action: 'SUBMIT' as const,
  caseId: '1',
  expectedVersion: '1',
  generation: 0,
  revisionNo: '1',
};

beforeEach(() => vi.resetAllMocks());

it('审批预览没读到时不说结果要核对', async () => {
  port.preview.mockRejectedValue(new Error('断网'));
  const flow = useEntryApproval();
  await flow.prepare(target);
  expect(flow.failure.value).toBe('failed');
  expect(flow.pending.value).toBe(false);
});

it('提交审批后断网，要先核对结果', async () => {
  port.preview.mockResolvedValue({ ...target, proof: '凭据', version: '1' });
  port.change.mockRejectedValue(new Error('断网'));
  const flow = useEntryApproval();
  await flow.prepare(target);
  await flow.confirm();
  expect(flow.failure.value).toBe('unknown');
  expect(flow.pending.value).toBe(true);
});

it('核对材料时单据没读到，直说没读到', async () => {
  port.read.mockRejectedValue(new Error('断网'));
  const flow = useVerification();
  await flow.load('1');
  expect(flow.failure.value).toBe('failed');
});
