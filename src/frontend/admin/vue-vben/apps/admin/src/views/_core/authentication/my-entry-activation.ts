// 首次激活只在当面交付期间保留凭据，使用平台原有设密协议。
import type { PersonnelGroups, PersonnelResult } from '#/api';

import { ref, shallowRef } from 'vue';

import { $t } from '@vben/locales';

import {
  personnelCommand,
  personnelFailure,
  personnelMessage,
  usePersonnel,
} from '#/api';
import { encryptPassword } from '#/stores/password';
import { validPassword } from '#/views/app/opm/user/list/user-fields';

type Self = PersonnelGroups['self'];
type Result = PersonnelResult<Self['ReadActivationResult']>;
interface ActivationForm {
  issueNo: string; // 当面领取的票号
  token: string; // 一次性凭据
  password: string; // 新密码
  repeat: string; // 本地核对
}

// 只传本人设密所需内容，密码确认不进入请求。
export function activationInput(form: ActivationForm) {
  const issueNo = form.issueNo.trim();
  const token = form.token.trim();
  if (
    !/^\d+$/.test(issueNo) ||
    !token ||
    !validPassword(form.password) ||
    form.repeat !== form.password
  )
    return;
  return { issueNo, token, password: encryptPassword(form.password) };
}

// 消费时间是完成激活的依据，不从普通账号状态猜测。
export function activationState(result?: Result) {
  if (result?.usedAt) return 'activated';
  return result?.issueNo ? 'issued' : 'unissued';
}

// 关闭、切换用户或失权后，一次性凭据不再显示。
function activationModel() {
  const ticket = shallowRef<PersonnelResult<Self['IssueActivation']>>(); // 当次发行
  const result = shallowRef<Result>(); // 用户管理可见的激活结果
  const failure = ref(''); // 安全错误提示
  const busy = ref(false); // 在途锁
  const pending = ref(false); // 结果未知
  const prior = ref<string>(); // 回查时识别是否仍为原票
  const serial = ref(0); // 弹窗生命周期
  // 不保留历史凭据和原始异常。
  function clear() {
    serial.value++;
    ticket.value = undefined;
    result.value = undefined;
    failure.value = '';
  }
  return { ticket, result, failure, busy, prior, pending, serial, clear };
}
type Model = ReturnType<typeof activationModel>;

// 已知问题只显示可公开文案，结果未知必须先查询。
function activationError(model: Model, kind: string, error: unknown) {
  const code = personnelFailure(error);
  if (kind !== 'read') model.pending.value = code === 'network' || code === 503;
  const key =
    kind === 'consume' ? 'myEntry.activationUnknown' : 'myEntry.issueUnknown';
  model.failure.value = model.pending.value ? $t(key) : personnelMessage(error);
}

// 状态查询不重复消费凭据，已知错误允许复用原请求重试。
async function perform(
  model: Model,
  kind: 'consume' | 'issue' | 'read',
  operation: () => Promise<void>,
) {
  if (model.busy.value || (model.pending.value && kind !== 'read'))
    return false;
  model.clear();
  model.busy.value = true;
  const serial = model.serial.value;
  try {
    await operation();
    return !model.failure.value && serial === model.serial.value;
  } catch (error) {
    activationError(model, kind, error);
    return false;
  } finally {
    if (serial !== model.serial.value) model.clear();
    model.busy.value = false;
  }
}

// 登录前不带公司或用户信息，回执不明时只能由用户管理回查。
function activationConsumer(model: Model, self: Self) {
  const create = () =>
    personnelCommand(self.ConsumeActivation, async () => ({ done: false }));
  let send = create();
  // 完成或主动关闭后丢弃凭据和请求正文。
  const reset = () => {
    send = create();
  };
  const consume = (form: ActivationForm) =>
    perform(model, 'consume', async () => {
      const input = activationInput(form);
      if (!input) {
        model.failure.value = $t('myEntry.activationInvalid');
        return;
      }
      const result = await send(input);
      if (!result.used) model.failure.value = $t('myEntry.activationInvalid');
    });
  return { consume, reset };
}

// 查到旧票不能认定新发放已完成。
function received(model: Model, row: Result) {
  model.result.value = row;
  if (
    model.pending.value &&
    (!row.issueNo || row.issueNo === model.prior.value)
  ) {
    model.failure.value = $t('myEntry.issueUnknown');
    return false;
  }
  model.pending.value = false;
  model.prior.value = row.issueNo;
  return true;
}

// 每次成功发放后结束这次请求，重发必须经本人再次核实。
function activationIssuer(model: Model, self: Self) {
  const command = () =>
    personnelCommand(self.IssueActivation, async () => ({ done: false }));
  let send = command();
  const issue = (userId: number) =>
    perform(model, 'issue', async () => {
      const result = await send({ userId });
      send = command();
      model.prior.value = result.issueNo;
      if (result.token) model.ticket.value = result;
      else model.failure.value = $t('myEntry.credentialsUnavailable');
    });
  // 结果不明时只查原账号，查询到旧票仍需继续查证。
  const read = (userId: number) =>
    perform(model, 'read', async () => {
      const row = await self.ReadActivationResult({ userId });
      if (received(model, row)) send = command();
    });
  return { issue, read };
}

// 发放和查看仅绑定当前用户抽屉，不复用上一人的凭据。
export function useActivation() {
  const model = activationModel();
  const { self } = usePersonnel(model.clear);
  const { consume, reset } = activationConsumer(model, self);
  const clear = () => {
    model.clear();
    reset();
  };
  return { ...model, ...activationIssuer(model, self), consume, clear };
}
