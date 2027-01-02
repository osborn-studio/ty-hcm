// 提交前的核对。规则与服务器相同，先拦下来，不占旧密码和凭据的次数。
import { $t } from '@vben/locales';

import { validPassword } from '#/views/app/opm/user/list/user-fields';

/** 两次输入的新密码。 */
export interface FreshPassword {
  fresh: string; // 新密码
  repeat: string; // 再输一次
}

/** 返回要提示的文字，没有问题时返回空。others 是同一张表单里别的必填内容。 */
export function passwordProblem(
  { fresh, repeat }: FreshPassword,
  ...others: string[]
) {
  if ([fresh, repeat, ...others].some((text) => !text))
    return $t('password.check.empty');
  if (!validPassword(fresh)) return $t('password.check.weak');
  return fresh === repeat ? undefined : $t('password.check.repeat');
}
