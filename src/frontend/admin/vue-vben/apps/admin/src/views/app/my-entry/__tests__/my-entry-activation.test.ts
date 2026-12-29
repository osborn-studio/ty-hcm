// 激活测试只用虚构的当面凭据和加密替身。
import { expect, it, vi } from 'vitest';

import {
  activationInput,
  activationState,
  useActivation,
} from '../../../_core/authentication/my-entry-activation';

vi.mock('@vben/locales', () => ({ $t: (key: string) => key }));
vi.mock('#/stores/password', () => ({ encryptPassword: () => '合成密文' }));
const self = vi.hoisted(() => ({
  ConsumeActivation: vi.fn(),
  IssueActivation: vi.fn(),
  ReadActivationResult: vi.fn(),
}));
// 只替换网络调用，保留公共幂等与错误分类。
vi.mock('#/api', async () => ({
  ...(await import('../../../../api/composables/personnel-command')),
  ...(await import('../../../../api/composables/personnel')),
  usePersonnel: () => ({ self }),
}));

const form = {
  issueNo: '9007199254740998',
  token: '虚构单次凭据',
  password: '虚构测试密码一二三',
  repeat: '虚构测试密码一二三',
};

it('首次设密只提交票号、单次凭据和协议密文，重复密码不一致时不受理', () => {
  expect(activationInput(form)).toEqual({
    issueNo: form.issueNo,
    token: form.token,
    password: '合成密文',
  });
  expect(activationInput({ ...form, repeat: '不同' })).toBeUndefined();
  expect(activationInput({ ...form, issueNo: '' })).toBeUndefined();
});

it('用户管理按账号查询结果，回查不显示单次凭据', async () => {
  self.IssueActivation.mockResolvedValue({ issueNo: '007', token: '虚构凭据' });
  self.ReadActivationResult.mockResolvedValue({
    issueNo: '007',
    usedAt: '2026-12-01T08:00:00Z',
  });
  const activation = useActivation();
  await activation.issue(7);
  expect(activation.ticket.value?.token).toBe('虚构凭据');
  await activation.read(7);
  expect(self.ReadActivationResult).toHaveBeenCalledWith({ userId: 7 });
  expect(activation.ticket.value).toBeUndefined();
  expect(activationState(activation.result.value)).toBe('activated');
});

it('本人激活响应未知时不自动设密第二次', async () => {
  self.ConsumeActivation.mockRejectedValueOnce(new Error('无回执'));
  const activation = useActivation();
  await activation.consume(form);
  await activation.consume(form);
  expect(self.ConsumeActivation).toHaveBeenCalledTimes(1);
  expect(activation.pending.value).toBe(true);
});

// 查询旧票时不解锁未知请求；确认已换票后才可另行办理。
it('发放结果不明时只查，返回新票后可以重新当面发放', async () => {
  const activation = useActivation();
  self.ReadActivationResult.mockResolvedValue({
    issueNo: '1',
    status: 'PENDING',
  });
  await activation.read(9);
  self.IssueActivation.mockRejectedValueOnce({ code: 503 });
  await activation.issue(9);
  await activation.read(9);
  expect(activation.pending.value).toBe(true);
  self.ReadActivationResult.mockResolvedValue({
    issueNo: '2',
    status: 'PENDING',
  });
  await activation.read(9);
  expect(activation.pending.value).toBe(false);
  self.IssueActivation.mockResolvedValue({ issueNo: '3', token: '虚构新票' });
  await activation.issue(9);
  expect(activation.ticket.value?.token).toBe('虚构新票');
});
