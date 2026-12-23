/**
 * 检测录入辅助（计划 555193 任务 0006 建；计划 203834 任务 0013 下沉共享）
 * 条目分组/本地录入模型/前端校验矩阵（镜像契约 §3.2 错误文案，后端兜底）。
 *
 * 后台 DAT 录入页与医生端录入页共用同一套模型与校验口径——两侧写各自的一份
 * 曾使医生端表单与 TST 条目目录彻底脱钩（硬编码选项 + itemId 恒 0，录入必丢）。
 */
import type {
  hearingtestservicev1_TestComboItemDetail,
  screeningservicev1_SaveResultItem,
  screeningservicev1_TestResult,
} from '#/api';

import { $t } from '@vben/locales';

// 组合挂载明细（TST 契约：含条目全量 item 与 testTypeName）
export type EntryComboItem = hearingtestservicev1_TestComboItemDetail;

// 单条目本地录入模型（与已录结果分离：提交失败保留已填内容）
export interface EntryModel {
  isMissing: boolean;
  missingNote: string;
  missingReason?: string;
  valueNum?: number;
  valueStr?: string;
}

// 条目分组（按 testTypeName 聚合，保持组合挂载序）
export interface EntryGroup {
  items: EntryComboItem[];
  typeName: string;
}

export function groupComboItems(items: EntryComboItem[]): EntryGroup[] {
  const groups: EntryGroup[] = [];
  const byName = new Map<string, EntryGroup>();
  for (const it of items ?? []) {
    const name = it.testTypeName ?? '';
    let g = byName.get(name);
    if (!g) {
      g = { items: [], typeName: name };
      byName.set(name, g);
      groups.push(g);
    }
    g.items.push(it);
  }
  return groups;
}

// 条目按侧别分组（医生端左右耳分栏渲染用；计划 203834 任务 0014）
export interface SideGroup {
  items: EntryComboItem[];
  side: string;
}

// 按 item.side 聚合，保持入参顺序（服务端已按 sort_order 升序）；无侧别归入 NONE
export function groupItemsBySide(items: EntryComboItem[]): SideGroup[] {
  const groups: SideGroup[] = [];
  const bySide = new Map<string, SideGroup>();
  for (const it of items ?? []) {
    const side = it.item?.side ?? 'NONE';
    let g = bySide.get(side);
    if (!g) {
      g = { items: [], side };
      bySide.set(side, g);
      groups.push(g);
    }
    g.items.push(it);
  }
  return groups;
}

// 是否有实质录入（空白条目不提交，避免把未填项当成「清空」误清既有结果）
export function hasEntryInput(model: EntryModel): boolean {
  if (model.isMissing) return true;
  if (model.valueNum !== undefined && model.valueNum !== null) return true;
  return !!model.valueStr;
}

// 已录结果 → 本地录入模型（展示值预填；COMPUTED 条目不进编辑模型）
export function modelFromResult(
  result?: screeningservicev1_TestResult,
): EntryModel {
  return {
    isMissing: result?.isMissing ?? false,
    missingNote: result?.missingNote ?? '',
    missingReason: result?.missingReason,
    valueNum: result?.valueNum,
    valueStr: result?.valueStr || undefined,
  };
}

// 模型快照（dirty 判定基线）
export function snapshotModels(models: Record<number, EntryModel>): string {
  return JSON.stringify(models);
}

// 单条目前端校验：返回错误文案（null=通过）。镜像服务端校验矩阵。
export function validateEntryItem(
  def: EntryComboItem,
  model: EntryModel,
): null | string {
  const item = def.item;
  const name = item?.name ?? '';
  // 缺测分支：原因必填 + OTHER 必填备注（≤200 字）
  if (model.isMissing) {
    if (!model.missingReason) {
      return `${name}：${$t('page.dat.entry.missingReasonRequired')}`;
    }
    if (model.missingReason === 'OTHER' && !model.missingNote.trim()) {
      return `${name}：${$t('page.dat.entry.missingNoteRequired')}`;
    }
    return null;
  }
  // 数值分支：范围校验（元数据缺失时放行，后端兜底）
  if (
    item?.dataType === 'NUMBER' &&
    model.valueNum !== undefined &&
    model.valueNum !== null
  ) {
    if (item.valueMax !== undefined && model.valueNum > item.valueMax) {
      return `${name}：${$t('page.dat.entry.valueAboveMax')}(${item.valueMax})`;
    }
    if (item.valueMin !== undefined && model.valueNum < item.valueMin) {
      return `${name}：${$t('page.dat.entry.valueBelowMin')}(${item.valueMin})`;
    }
  }
  return null;
}

// 模型 → 提交载荷（仅有实质内容或缺测标记的条目；COMPUTED 由调用方排除）
export function modelToSaveItem(
  itemId: number,
  model: EntryModel,
): screeningservicev1_SaveResultItem {
  return {
    isMissing: model.isMissing,
    itemId,
    missingNote: model.isMissing ? model.missingNote || undefined : undefined,
    missingReason: model.isMissing ? (model.missingReason as any) : undefined,
    valueNum: model.isMissing ? undefined : model.valueNum,
    valueStr: model.isMissing ? undefined : model.valueStr,
  };
}
