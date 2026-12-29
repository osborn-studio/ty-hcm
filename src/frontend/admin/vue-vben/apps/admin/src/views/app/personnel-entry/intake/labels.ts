// 只翻译业务词条，不显示内部标识。
import { $t } from '@vben/locales';

// 本卡三个入口共用提示。
export function t(key: string, data: Record<string, number | string> = {}) {
  return $t('personnelIntake.' + key, data);
}
