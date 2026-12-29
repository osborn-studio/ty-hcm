// 本人和代录共用相同的资料及材料约束。
import { expect, it } from 'vitest';

import {
  entryFields,
  entryMaterials,
  entryWarnings,
  materialName,
  missingEntry,
} from '../shared/fields';

const values = {
  name: '虚构员工',
  'bank.number': '00001234',
  'identity.kind': 'CN_ID',
};

// 只展示现值和有权改动的字段。
it('仅退回项可填，已有值只读，缺少的项指向具体控件', () => {
  const form = {
    values,
    allowed: ['phone', 'identity.number', 'identity.photo', 'bank.photo'],
  };
  const fields = entryFields(form);
  expect(fields.filter((row) => row.editable).map((row) => row.key)).toEqual([
    'phone',
    'identity.number',
  ]);
  expect(fields.map((row) => row.key)).not.toContain('bank.name');
  expect(fields.find((row) => row.key === 'bank.number')?.value).toBe(
    '00001234',
  );
  expect(missingEntry(form)).toEqual([
    'phone',
    'identity.number',
    'ID_FRONT',
    'ID_BACK',
    'BANK_CARD',
  ]);
});

// 身份证分面、合件以及其他证件分别检查应交的份数。
it('一份含两面和两份分开都可交，选交件不拦提交', () => {
  const form = {
    values,
    allowed: ['identity.photo', 'bank.photo', 'registration', 'materials'],
  };
  expect(missingEntry({ ...form, both: true })).toEqual([
    'ID_BOTH',
    'BANK_CARD',
  ]);
  expect(
    missingEntry({ ...form, uploaded: ['ID_FRONT', 'BANK_CARD'] }),
  ).toEqual(['ID_BACK']);
  expect(
    missingEntry({ ...form, uploaded: ['ID_FRONT', 'ID_BACK', 'BANK_CARD'] }),
  ).toEqual([]);
  expect(
    missingEntry({ ...form, both: true, uploaded: ['ID_BOTH', 'BANK_CARD'] }),
  ).toEqual([]);
  expect(
    missingEntry({ ...form, values: { 'identity.kind': 'PASSPORT' } }),
  ).toEqual(['ID_INFO', 'BANK_CARD']);
});

// 现有齐件标志和当前页上传回执都可用于回显。
it('现有资料不重拍，只允许补缺的银行卡，名称只用材料与序号', () => {
  const form = {
    values: { ...values, 'identity.photo': '1' },
    allowed: ['bank.photo'],
  };
  expect(missingEntry(form)).toEqual(['BANK_CARD']);
  expect(
    entryMaterials(form)
      .filter((row) => row.editable)
      .map((row) => row.category),
  ).toEqual(['BANK_CARD']);
  expect(materialName('身份证人像面', 2)).toBe('身份证人像面 2');
});

// 识别只作提醒，识别不到不显示空对照。
it('识别不影响齐件检查，不展示未授权读数和空白比对', () => {
  const form = {
    values,
    allowed: [],
    recognized: { 'bank.number': '00001235', phone: '0000' },
  };
  expect(entryWarnings(form)).toEqual([
    { key: 'bank.number', value: '00001234', recognized: '00001235' },
  ]);
  expect(entryWarnings({ ...form, recognized: undefined })).toEqual([]);
  expect(missingEntry(form)).toEqual([]);
});
