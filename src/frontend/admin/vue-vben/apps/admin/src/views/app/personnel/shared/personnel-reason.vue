<script setup lang="ts">
// 业务页说明操作后果，确认失败保留本次输入。
import { useVbenModal } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '../../../../adapter/form';
import { onPersonnelClear, personnelMessage } from '../../../../api';

const props = defineProps<{
  consequence: string; // 操作影响
  label?: string; // 具体原因标题
  save: (reason: string) => Promise<unknown>; // 原办理命令
  title: string; // 业务动作
}>();
let busy = false; // 表单校验与提交共用点击锁
let epoch = 0; // 关闭后不再接纳迟到的校验与保存

const [Form, form] = useVbenForm({
  showDefaultActions: false,
  layout: 'vertical',
  wrapperClass: 'grid-cols-1',
  // 原因框使用内置必填规则。
  schema: [
    {
      component: 'Textarea',
      fieldName: 'reason',
      label: props.label ?? $t('personnel.reason'),
      rules: 'required',
      // 占满一行，手机上才好写。
      componentProps: {
        class: 'w-full',
        maxlength: 500,
        rows: 4,
        showCount: true,
      },
    },
  ],
});
// 保存期间不允许误关，失权清场优先。
const [Modal, modal] = useVbenModal({
  onConfirm: confirm,
  onBeforeClose: () => !busy,
  onOpenChange(open) {
    if (!open) reset();
  },
});

// 关闭后禁止保留上一次的说明。
function reset() {
  epoch++;
  void form.resetForm();
}

// 按正文要求检查去除空白后的原因。
async function readReason() {
  const validation = await form.validate();
  if (!validation.valid) return;
  const values = await form.getValues();
  const reason = String(values.reason ?? '').trim();
  if (reason) return reason;
  notification.error({ message: $t('personnel.reasonRequired') });
}

// 连点只执行一次，失败交由用户核对原内容。
async function confirm() {
  if (busy) return;
  const ticket = epoch;
  lock(true);
  try {
    const reason = await readReason();
    if (ticket !== epoch || !reason) return;
    // 校验期间若失权则不再提交。
    await props.save(reason);
    if (ticket === epoch) close();
  } catch (error) {
    const message = personnelMessage(error);
    if (ticket === epoch && message) notification.error({ message });
  } finally {
    if (ticket === epoch) lock(false);
  }
}

// 同步框架按钮的加载状态。
function lock(value: boolean) {
  busy = value;
  modal.setState({ confirmLoading: value });
}

// 失权也要立即关闭并删除草稿。
function close() {
  lock(false);
  reset();
  modal.close();
}
onPersonnelClear(close);
defineExpose({ open: () => modal.open(), close });
</script>

<template>
  <Modal
    :title="title"
    :confirm-text="title"
    :cancel-text="$t('personnel.cancel')"
  >
    <p class="mb-4 break-words">{{ consequence }}</p>
    <Form />
  </Modal>
</template>
