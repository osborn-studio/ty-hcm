// 账号和口令两个输入框。登录页和飞书绑定页共用。
import type { VbenFormSchema } from '@vben/common-ui';

import { z } from '@vben/common-ui';
import { $t } from '@vben/locales';

/** 一个必填输入框。 */
function field(
  fieldName: 'password' | 'username',
  component: 'VbenInput' | 'VbenInputPassword',
  placeholder: string,
): VbenFormSchema {
  const message = $t(`authentication.${fieldName}Tip`);
  return {
    component,
    componentProps: { placeholder },
    fieldName,
    label: $t(`authentication.${fieldName}`),
    rules: z.string().min(1, { message }),
  };
}

/** 读取当前语言的输入框定义。 */
export function accountForm(): VbenFormSchema[] {
  return [
    field('username', 'VbenInput', $t('authentication.usernameTip')),
    field('password', 'VbenInputPassword', $t('authentication.password')),
  ];
}
