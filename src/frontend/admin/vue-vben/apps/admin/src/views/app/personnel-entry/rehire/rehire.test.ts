// 图21复用资料按当前业务日和本次授权裁剪。
import { expect, it, vi } from 'vitest';

import { formerProfile, proofTransfer, priorIssue } from './rehire';

const fields = {
  name: '合成员工',
  phone: '10000000001',
  'identity.number': '0009',
  'bank.number': '0008',
  'identity.dueOn': '2026-12-29',
  'bank.dueOn': '2026-12-28',
  company: '原公司键',
  store: '原门店键',
  staffNo: '0004',
  lastDay: '2026-11-01',
  salary: '0007',
};
const row = { fields, names: { company: '合成公司' }, photos: ['原件'] };

// 到期当日不能展示，即使结薪暂缓也不借用旧件。
it('只带出尚未到期的证件，银行卡到期提示重填，历史岗位不带入', () => {
  const result = formerProfile(row, '2026-12-28');
  expect(result.profile).toEqual({
    name: '合成员工',
    phone: '10000000001',
    identityNumber: '0009',
  });
  expect(result.reenter).toEqual(['bank']);
  expect(result.history).toEqual({
    company: '合成公司',
    staffNo: '0004',
    lastDay: '2026-11-01',
  });
  expect(JSON.stringify(result)).not.toContain('0008');
});

// 没有授权时整块不展示，没有明确时限不能猜测可复制。
it('清除原件、权限缺失或缺少当前公司日期时不带出号码', () => {
  expect(formerProfile({}, '2026-12-28')).toEqual({
    profile: {},
    history: {},
    reenter: [],
  });
  expect(
    formerProfile(
      { ...row, fields: { ...fields, 'identity.clearedOn': '2026-12-01' } },
      '2026-12-28',
    ).reenter,
  ).toEqual(['identity', 'bank']);
  expect(formerProfile(row, '').profile).toEqual({
    name: '合成员工',
    phone: '10000000001',
  });
});

// 证明只关联已准备的版本，旧工号不放入发单请求。
const input = {
  name: '合成甲',
  company: '甲',
  store: '新店',
  login: 'synthetic',
  mode: 'SELF',
  start: '2026-12-20',
};
// 合成原任职和证明。
const source = {
  store: '旧店',
  formerName: '原甲',
  number: '0003',
  from: '2021-01-01',
  until: '2025-05-01',
  note: '合成证明',
  previousId: '008',
};
const file = {
  extension: 'jpg',
  requestId: crypto.randomUUID(),
  size: '3',
  digest: '摘要',
};
// 备证和归单。
it('退补原号保留前零，首次声明和归单均不传播旧资料到新用工安排', async () => {
  const issue = priorIssue(input, '00012');
  const api = {
    PrepareOldStaff: vi
      .fn()
      .mockResolvedValue({ revisionId: '009', version: '0002' }),
    UploadOldStaff: vi.fn().mockResolvedValue({ state: 'PENDING' }),
  };
  const send = proofTransfer(api, issue, source);

  await send({ ...file, phase: 'BEGIN' });
  await send({ ...file, phase: 'ATTACH' });
  verifyUpload(api, issue);
});
// 核对入职正文与证明隔离。
function verifyUpload(
  api: Record<'PrepareOldStaff' | 'UploadOldStaff', unknown>,
  issue: ReturnType<typeof priorIssue>,
) {
  expect(api.PrepareOldStaff).toHaveBeenCalledWith({
    ...source,
    ...file,
    company: '甲',
    issue,
  });
  expect(api.UploadOldStaff).toHaveBeenLastCalledWith({
    revisionId: '009',
    expectedVersion: '0002',
    phase: 'ATTACH',
  });
  expect(issue).not.toHaveProperty('number');
  expect(issue.terms?.store).toBe('新店');
  expect(issue.registration).toBe('00012');
}
