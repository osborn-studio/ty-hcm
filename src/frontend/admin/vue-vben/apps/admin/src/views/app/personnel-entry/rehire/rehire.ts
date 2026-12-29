// 重新入职的历史资料只供核对，不参与用工条件和工资的组装。
import type { DailyRow } from '../../personnel/roster-daily';
import type { Values } from '../issue';

import type { MaterialPart, PersonnelGroups, PersonnelResult } from '#/api';

import { documentStatus } from '../../personnel/detail/model';
import { screenValue } from '../../personnel/roster-daily';
import { issueContent } from '../issue';

type Entry = PersonnelGroups['entry'];
type Preparation = Parameters<Entry['PrepareOldStaff']>[0];
// 核对回执只返回原单已填项，与备证请求分开处理。
export type Old = Partial<PersonnelResult<Entry['PrepareOldStaff']>>;
export type Source = Pick<
  Preparation,
  'formerName' | 'from' | 'note' | 'number' | 'previousId' | 'store' | 'until'
>;
export type Issue = NonNullable<Preparation['issue']>;
type ProofApi = Pick<Entry, 'PrepareOldStaff' | 'UploadOldStaff'>;

// 只保留有值的显示项。
function compact(values: Record<string, string | undefined>) {
  return Object.fromEntries(
    Object.entries(values).filter(
      (item): item is [string, string] => !!item[1],
    ),
  );
}

// 缺少核准业务日不复用，延期保管不延长原用途。
export function formerProfile(row: DailyRow, day: string) {
  const fields = row.fields ?? {};
  const reenter: string[] = [];
  const profile = compact({ name: fields.name, phone: fields.phone });
  // 证件和银行卡分开核实，未授权整组不提示。
  for (const kind of ['identity', 'bank'] as const) {
    const status = documentStatus(row, kind);
    if (!status) continue;
    const due = status.label === 'clearDate' ? status.day : undefined;
    if (!day || !due || due <= day) {
      reenter.push(kind);
      continue;
    }
    Object.assign(profile, reusable(kind, fields));
  }
  return { profile, history: historyFields(row), reenter };
}

// 只有处在可复制期限内的特定字段可重用。
function reusable(kind: string, fields: Record<string, string>) {
  if (kind === 'bank')
    return compact({
      bankName: fields['bank.name'],
      bankNumber: fields['bank.number'],
    });
  return compact({
    identityType: fields['identity.kind'],
    identityNumber: fields['identity.number'],
  });
}

// 旧公司和门店不回退到编号。
function historyFields(row: DailyRow) {
  const keys = ['company', 'store', 'position', 'staffNo', 'date', 'lastDay'];
  return compact(
    Object.fromEntries(keys.map((key) => [key, screenValue(row, key, '')])),
  );
}

// 核准原号按发单原文复核，保留前零，禁止把号码混入入职字段。
export function priorIssue(values: Values, registration?: string): Issue {
  return {
    ...issueContent(values),
    confirmed: true,
    draft: undefined,
    requestId: crypto.randomUUID(),
    registration,
  };
}

// 同一份证明在准备后始终使用服务端返回的版次。
export function proofTransfer(api: ProofApi, issue: Issue, source: Source) {
  let prior: Old | undefined;
  let current = ''; // 替换证明不沿用旧摘要
  return async (part: MaterialPart) => {
    const { phase, partDigest, content, ordinal, ...header } = part;
    if (!prior || current !== part.requestId) {
      const form = { ...source, issue, company: issue.terms?.company };
      prior = await api.PrepareOldStaff({ ...form, ...header });
      current = part.requestId;
    }
    const { revisionId, version: expectedVersion } = prior;
    if (!revisionId || !expectedVersion)
      throw Object.assign(new Error('PER_CONFLICT'), { code: 409 });
    const data = phase === 'PART' ? { ordinal, partDigest, content } : {};
    return api.UploadOldStaff({ revisionId, expectedVersion, phase, ...data });
  };
}
