// 备注以当前获权版本为基准，冲突期间保留填写原文。
import type { DailyRow } from '../roster-daily';

import { reactive } from 'vue';

type Note = Pick<DailyRow, 'note' | 'noteVersion'>;

class Editor {
  draft: string; // 当前输入
  latest?: Note; // 待核对版本
  private base: Note; // 最近确认的版本

  // 只复制备注及其版本，不保留工资与照片。
  constructor(row: Note) {
    this.base = { note: row.note, noteVersion: row.noteVersion };
    this.draft = row.note ?? '';
  }

  // 使用完整字符计数，保留换行。
  get length() {
    return [...this.draft].length;
  }

  // 左右对照与编辑框分别展示，最新值可为空。
  get comparison() {
    return this.latest
      ? { before: this.latest.note ?? '', after: this.draft }
      : undefined;
  }

  // 仅发送变动的备注，清空需要显式确认。
  request(confirm: boolean) {
    const clear = !this.draft;
    if (
      this.latest ||
      !this.base.noteVersion ||
      this.length > 500 ||
      this.draft === (this.base.note ?? '') ||
      (clear && !confirm)
    )
      throw Object.assign(new Error('PER_INVALID'), { code: 400 });
    return {
      note: this.draft,
      updateMask: 'note',
      expectedVersion: this.base.noteVersion,
      clear,
      confirm: clear && confirm,
    };
  }

  // 保存冲突只更新比较依据。
  conflict(row: Note) {
    this.latest = { note: row.note, noteVersion: row.noteVersion };
  }

  // 用户确认后才切到新版本，仍需主动保存。
  keepDraft() {
    if (this.latest) this.base = this.latest;
    this.latest = undefined;
  }

  // 取消不改变详情其他内容。
  cancel() {
    this.keepDraft();
    this.draft = this.base.note ?? '';
  }
}

// 每次切换任职重新创建，避免交叉写入。
export function noteEditor(row: Note) {
  return reactive(new Editor(row));
}

// 响应丢失后回读同一工作，只用较新且与本次原文一致的结果确认。
export function noteResult(
  input: { expectedVersion: string; note: string },
  row: Note,
) {
  const version = row.noteVersion;
  if (
    !version ||
    version === input.expectedVersion ||
    (row.note ?? '') !== input.note
  )
    return { done: false as const };
  return { done: true as const, value: { version } };
}
