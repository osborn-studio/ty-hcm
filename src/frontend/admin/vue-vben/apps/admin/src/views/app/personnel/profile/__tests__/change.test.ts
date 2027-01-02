// 图 40 经办权限、资料更新与旧资料隔离。
import { expect, it } from 'vitest';

import {
  cardDigits,
  changeInput,
  fieldsFor,
  materialSlots,
  numberKey,
  profileIssue,
  refusedNumber,
} from '../change';

// 两家公司由服务端一次判定，不按前端所见公司推断。
it('只使用获准操作，缺权时不透露另一家公司', () => {
  expect(fieldsFor(['requestName'], 'identity')).toEqual(['NAME']);
  expect(fieldsFor([], 'phone')).toEqual([]);
  expect(fieldsFor(['changePhone'], 'phone')).toEqual(['PHONE']);
  expect(profileIssue({ code: 403, message: '示例乙公司' })).toBe('transfer');
});

// 使用带前零的合成卡号，边界也按文本处理。
it('去空格、保留前零，只接受十二至十九位数字', () => {
  expect(cardDigits('0000 0000 0001')).toBe('000000000001');
  expect(cardDigits('0'.repeat(19))).toBe('0'.repeat(19));
  for (const value of ['0'.repeat(11), '0'.repeat(20), '0000a00000000'])
    expect(cardDigits(value)).toBeUndefined();
});

// 经办从原详情获得姓名，更正不能写入工资。
const target = {
  personId: '90071992547409933',
  basis: 'scope',
  name: '示例甲',
};
const reason = '本人申请'; // 合成原因
const upload = { assetId: '007', assetEdition: '03' }; // 合成材料回执

// 手机直接保存，拒绝无原因和提交原值。
it('只提交发生变化的手机和原因', () => {
  const phone = '10000000001';
  const data = { reason, phone, salary: '20' };
  expect(changeInput('PHONE', target, data)).toEqual({
    personId: target.personId,
    basis: 'scope',
    region: '86',
    phone,
    reason,
  });
  expect(changeInput('PHONE', { ...target, phone }, data)).toBeUndefined();
  expect(changeInput('PHONE', target, { phone, reason: ' ' })).toBeUndefined();
});

// 工资卡必须使用本人姓名和当前照片。
it('不能换持卡人或漏交新卡照片', () => {
  const data = {
    bank: '示例银行',
    number: '0000 0000 0001',
    holder: '他人',
    reason,
  };
  expect(changeInput('CARD', target, data)).toBeUndefined();
  expect(changeInput('CARD', target, data, { BANK_CARD: upload })).toEqual({
    personId: target.personId,
    basis: 'scope',
    bank: data.bank,
    number: '000000000001',
    holder: target.name,
    reason,
    photoId: '007',
    photoEdition: '03',
  });
});

// 补证和普通更正采用同一审批接口，材料完整度不同。
// 虚构证件及有效期。
const data = {
  kind: 'CN_ID',
  value: '000000200001010051',
  expiry: '2030-02-01',
  reason,
  verified: true,
};

it('补证缺任何一面或证明时不能提交，护照只取资料页', () => {
  const missing = { ...target, missing: true };
  const assets = { PROOF: upload, ID_FRONT: upload };
  expect(materialSlots('ID', true, 'PASSPORT')).toEqual(['ID_INFO', 'PROOF']);
  expect(changeInput('ID', missing, data, assets)).toBeUndefined();
  expect(
    changeInput('ID', missing, data, { ...assets, ID_BACK: upload }),
  ).toMatchObject({
    field: 'ID',
    proofId: '007',
    proofEdition: '03',
    expiry: data.expiry,
  });
  expect(
    changeInput('NAME', target, { value: '示例乙', reason }),
  ).toBeUndefined();
});

// 证件重复必须指向合并，不把普通冲突说成另一人的档案。
it('只区分后台确认的重复证件，无权时不暴露冲突类型', () => {
  const reason = 'PER_DOCUMENT_DUPLICATE';
  expect(profileIssue({ code: 409, reason })).toBe('duplicate');
  expect(profileIssue({ code: 409, reason: 'PER_CONFLICT' })).toBe('changed');
  expect(profileIssue({ code: 403, reason })).toBe('transfer');
});

// 页面只有后四位，新旧号码相同由后台判断，不能说成资料已被别人改过。
it('后台确认号码没有变化时单独提示，无权时不说明原因', () => {
  const reason = 'PER_NUMBER_UNCHANGED';
  expect(profileIssue({ code: 409, reason })).toBe('sameNumber');
  expect(profileIssue({ code: 403, reason })).toBe('transfer');
});

// 只差空格的卡号算没改，证件换了种类算改过。
it('号码改过才放开再次提交', () => {
  expect(numberKey('CARD', { number: '0000 1234 5678' })).toBe('000012345678');
  const before = numberKey('ID', { kind: 'CN_ID', value: ' TEST0002 ' });
  expect(numberKey('ID', { kind: 'CN_ID', value: 'TEST0002' })).toBe(before);
  expect(numberKey('ID', { kind: 'OTHER', value: 'TEST0002' })).not.toBe(
    before,
  );
  expect(refusedNumber('duplicate')).toBe(true);
  expect(refusedNumber('sameNumber')).toBe(true);
  expect(refusedNumber('changed')).toBe(false);
});
