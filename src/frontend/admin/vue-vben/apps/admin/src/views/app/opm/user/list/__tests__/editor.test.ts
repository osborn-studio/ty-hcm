// 企业办理的个人资料、身份、业务范围和管理员请求必须共用一份审批快照。
import { describe, expect, it } from 'vitest';

import {
  editorAllowed,
  editorChange,
  editorIssue,
  hasIntent,
  initialIntent,
  matchesEditor,
  positionQuery,
  validReview,
} from '../editor';

const row = {
  id: 18,
  username: 'lead',
  realname: '店长',
  version: '927',
  roleIds: [7],
};
const admin = {
  userId: 18,
  actions: ['ADD'],
  guardVersion: '8',
  ceilingUntil: '2099-12-01T00:00:00Z',
  personKey: 'lead',
  bookName: '甲',
};
const snapshot = {
  guardVersion: '8',
  account: { ...row, status: 'NORMAL', version: '4', personKey: 'lead' },
  administrator: admin,
};
const codes = [
  'directory:user:read',
  'directory:user:write',
  'hcm:books:enabled',
  'hcm:account:manage',
];
describe('统一办理入口', () => {
  it('选账用户编辑只获取当前有效岗位，岗位维护和原版查询保持不变', () => {
    expect(positionQuery('user', 'position', true)).toEqual({
      all: true,
      status: 'ON',
    });
    expect(positionQuery('position', 'position', true)).toEqual({ all: true });
    expect(positionQuery('user', 'role', true)).toEqual({ all: true });
    expect(positionQuery('user', 'position', false)).toEqual({ all: true });
  });

  it('选账与用户目录读写、账号管理资格同时满足才可读取编辑快照', () => {
    expect(editorAllowed(codes)).toBe(true);
    for (const code of codes)
      expect(editorAllowed(codes.filter((item) => item !== code))).toBe(false);
    expect(editorAllowed([...codes, 'hcm:books:required'])).toBe(false);
    expect(matchesEditor(snapshot, row)).toBe(true);
    expect(matchesEditor(snapshot, { ...row, id: 2 })).toBe(false);
    expect(matchesEditor({ guardVersion: '9' }, {})).toBe(true);
    expect(matchesEditor({ guardVersion: '9' }, row)).toBe(false);
  });

  it('普通修改保持原保存方式，仅敏感意图要求原因', () => {
    const intent = initialIntent();
    expect(hasIntent(intent)).toBe(false);
    intent.identity = 'DISABLE';
    expect(hasIntent(intent)).toBe(true);
    expect(editorIssue(snapshot, intent)).toBe('reasonError');
    intent.reason = '停用';
    expect(editorIssue(snapshot, intent)).toBeUndefined();
  });

  it.each([
    ' 首尾空白',
    '首尾空白 ',
    '含\u0000空字符',
    '\u0085',
    '\u0085a',
    'a\u0085',
  ])('整单原因严格拒绝非法原始输入 %j', (reason) => {
    const intent = { ...initialIntent(), identity: 'DISABLE', reason };
    expect(editorIssue(snapshot, intent)).toBe('reasonError');
  });

  it.each([
    ['ascii', 'a'],
    ['非 BMP', '😀'],
  ])('整单原因按 Unicode 码点接受 %s 500 字并拒绝 501 字', (_, char) => {
    const intent = {
      ...initialIntent(),
      identity: 'DISABLE',
      reason: char.repeat(500),
    };
    expect(editorIssue(snapshot, intent)).toBeUndefined();
    expect(editorChange(snapshot, intent, row).reason).toBe(char.repeat(500));
    intent.reason = char.repeat(501);
    expect(editorIssue(snapshot, intent)).toBe('reasonError');
  });

  it('整单按服务端空白集合保留 BOM 和内部换行，混排按码点计数', () => {
    const reason = `\uFEFFa\n${'😀'.repeat(497)}`;
    const intent = { ...initialIntent(), identity: 'DISABLE', reason };
    expect(editorIssue(snapshot, intent)).toBeUndefined();
    expect(editorChange(snapshot, intent, row).reason).toBe(reason);
    expect(editorIssue(snapshot, { ...intent, reason: `${reason}a` })).toBe(
      'reasonError',
    );
  });

  it('仅换绑时保留空目录掩码，账号、授权和目录三个版本互不覆盖', () => {
    const intent = {
      ...initialIntent(),
      reason: '人员核对',
      identity: 'REBIND',
      personKey: 'lead',
    };
    expect(editorIssue(snapshot, intent)).toBe('personError');
    intent.personKey = 'next';
    expect(editorIssue(snapshot, intent)).toBeUndefined();
    const command = editorChange(snapshot, intent, row, undefined);
    expect(command).toMatchObject({
      accountVersion: '4',
      guardVersion: '8',
      identityAction: 'REBIND',
      personKey: 'next',
      reason: '人员核对',
      directory: { id: 18, expectedVersion: '927', updateMask: [], data: {} },
    });
    expect(command.directory?.requestKey).toBeTruthy();
    expect(command.administrator).toBeUndefined();
  });

  it('新建时可同时选择核准人员，账号版本缺省，未选择人员不允许提交绑定', () => {
    const intent = { ...initialIntent(), identity: 'BIND', reason: '入职' };
    expect(editorIssue({ guardVersion: '8' }, intent)).toBe('personError');
    intent.personKey = 'new';
    const command = editorChange({ guardVersion: '8' }, intent, {}, undefined);
    expect(command.accountVersion).toBeUndefined();
    expect(command.personKey).toBe('new');
  });

  it('增设管理人使用核准窗口，不通过 roleIds 授予身份，拒绝越期及非获准动作', () => {
    const intent = {
      ...initialIntent(),
      admin: 'ADD',
      reason: '授权',
      until: '2100-01-01T00:00:00Z',
    };
    expect(editorIssue(snapshot, intent)).toBe('timeError');
    intent.until = '2099-01-01T00:00:00Z';
    expect(editorIssue(snapshot, intent)).toBeUndefined();
    const command = editorChange(snapshot, intent, row, undefined);
    expect(command.administrator).toMatchObject({
      action: 'ADD',
      userId: 18,
      guardVersion: '8',
      reason: '授权',
      requestKey: command.directory?.requestKey,
    });
    expect(command.directory?.data).not.toHaveProperty('roleIds');
    expect(editorIssue(snapshot, { ...intent, admin: 'HANDOVER' })).toBe(
      'adminError',
    );
    expect(editorIssue(snapshot, { ...intent, identity: 'UNBIND' })).toBe(
      'combineError',
    );
  });

  it('影响预览必须关联原版本和动作，不能以不完整响应确认', () => {
    const intent = { ...initialIntent(), identity: 'DISABLE', reason: '离职' };
    const command = editorChange(snapshot, intent, row, undefined);
    const impact = {
      guardVersion: '8',
      identity: { action: 'DISABLE', assignments: '1', delegations: '0' },
    };
    expect(validReview(command, impact)).toBe(true);
    expect(validReview(command, { ...impact, guardVersion: '7' })).toBe(false);
    expect(validReview(command, { ...impact, identity: undefined })).toBe(
      false,
    );
    expect(
      validReview(command, {
        ...impact,
        identity: { ...impact.identity, action: 'ENABLE' },
      }),
    ).toBe(false);
  });
});
