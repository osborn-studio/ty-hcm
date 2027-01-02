// 改版后新加的文字放在单独的语言文件，原有文字仍用 myEntry。
import { $t } from '@vben/locales';

/** 取一条新文字，带数字或名称时一并传入。 */
export function text(key: string, values?: Record<string, number | string>) {
  return values ? $t(`osMine.${key}`, values) : $t(`osMine.${key}`);
}
