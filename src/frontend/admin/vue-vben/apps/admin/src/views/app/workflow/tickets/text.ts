// 审批、异动、离职改版后的新文案。
import { $t } from '@vben/locales';

// 业务名称仍用各业务自己的词条，这里只放页头、提示和手机清单的说法。
export function say(key: string, values?: Record<string, number | string>) {
  return values ? $t(`osMoves.${key}`, values) : $t(`osMoves.${key}`);
}
