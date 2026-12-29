// 逐行预检和确认只使用后端按登记号给出的结论。
import type { PersonnelGroups, PersonnelResult } from '#/api';

type Reply = PersonnelResult<PersonnelGroups['entry']['PreviewIntake']>;
export type Line = Partial<NonNullable<Reply['lines']>[number]>;
export interface Issue {
  row: number; // 表内行号
  column: number; // 表内列号
  problem: string; // 安全字典提示
  fix: string; // 更正办法
}

// 问题清单不展开原行，不包含额外资料。
export function issueRows(rows: Partial<Issue>[]) {
  return rows.map(({ row, column, problem, fix }) => ({
    row,
    column,
    problem,
    fix,
  }));
}

// 按业务组去重，未核实、失效、待处理的行都不能发单。
export function splitLines(lines: Line[] = []) {
  const ready = new Map<string, Line>();
  const accepted: Line[] = [];
  const problems: Line[] = [];
  // 原件有错时可能没有组键，仍须逐行展示。
  for (const line of lines) {
    if (line.state === 'ELIGIBLE' && line.key) ready.set(line.key, line);
    else if (line.state === 'ACCEPTED') accepted.push(line);
    else problems.push(line);
  }
  // 避免异常重复回包内的冲突去向。
  for (const line of [...accepted, ...problems]) {
    if (line.key) ready.delete(line.key);
  }
  return { ready: [...ready.values()], accepted, problems };
}

// 必须使用此次预检的核实记录和快照，不可单凭选择结果发单。
export function confirmBody(
  request: Parameters<PersonnelGroups['entry']['ConfirmIntake']>[0],
  result: { lines?: Line[]; snapshot?: string },
) {
  const keys = splitLines(result.lines).ready.flatMap((line) =>
    line.key ? [line.key] : [],
  );
  if (keys.length === 0 || !result.snapshot) return;
  return { ...request, snapshot: result.snapshot, keys };
}

// 新人核准模板，行列位置均从一开始。
const columns = [
  'registration',
  'name',
  'loginName',
  'company',
  'store',
  'post',
  'employment',
  'group',
  'salary',
  'start',
  'trial',
  'noTrial',
  'seat',
  'reason',
] as const;

// 未知位置只展示原始列号。
export function columnField(column: number) {
  return columns[column - 1];
}
