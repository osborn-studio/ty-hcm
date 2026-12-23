<script lang="ts" setup>
import { useAccess } from '@vben/access';
import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { Modal, notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchListStores,
  PaginationQuery,
  useForceVerify,
  useVerify,
} from '#/api';

// 主办方判定（setup 期一次性求值；显示门店选择 + 强制核销，店员核销门店由服务端取绑定门店）
const { hasAccessByRoles } = useAccess();
const isMainOrganizer = hasAccessByRoles([
  'sys:platform_admin',
  'sys:tenant_manager',
]);

const { mutateAsync: verify } = useVerify();
const { mutateAsync: forceVerify } = useForceVerify();

// 核销表单 schema（主办方追加核销门店选择；静态数组，useVbenForm 不接受 computed schema）
const schema: any[] = [
  {
    component: 'Input',
    fieldName: 'verifyCode',
    label: $t('page.verification.verifyCode'),
    componentProps: {
      placeholder: $t('page.verification.verifyPlaceholder'),
      allowClear: true,
      maxlength: 8,
    },
    rules: 'required',
  },
];
if (isMainOrganizer) {
  schema.push({
    component: 'ApiSelect',
    fieldName: 'actualVerifyStoreId',
    label: $t('page.verification.actualStore'),
    componentProps: {
      showSearch: true,
      allowClear: false,
      placeholder: $t('ui.placeholder.select'),
      filterOption: (input: string, option: any) =>
        option.label.toLowerCase().includes(input.toLowerCase()),
      afterFetch: (data: any[]) =>
        data.map((item: any) => ({ label: item.name, value: item.id })),
      api: async () => {
        const result = await fetchListStores(
          new PaginationQuery({ formValues: { status: 'ENABLED' } }),
        );
        return result.items;
      },
    },
    rules: 'selectRequired',
  });
}

const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,
  commonConfig: { componentProps: { class: 'w-full' } },
  schema,
});

const [Drawer, drawerApi] = useVbenDrawer({
  onCancel() {
    drawerApi.close();
  },
});

function setLoading(loading: boolean) {
  drawerApi.setState({ loading });
}

// 执行核销（force=true 强制核销，仅主办方）
async function doVerify(force = false) {
  const validate = await baseFormApi.validate();
  if (!validate.valid) return;
  setLoading(true);
  const values = await baseFormApi.getValues();
  // F-4：核销码仅保留数字、截断 8 位（前端清洗，后端兜底格式校验）
  const verifyCode = (values.verifyCode as string)
    .replaceAll(/\D/g, '')
    .slice(0, 8);
  const actualVerifyStoreId = values.actualVerifyStoreId as number;
  try {
    const resp = force
      ? await forceVerify({ verifyCode, actualVerifyStoreId })
      : await verify({ verifyCode, actualVerifyStoreId });
    // 幂等区分：alreadyVerified=true 已被他人核销（信息提示，非错误）
    if (resp.alreadyVerified) {
      notification.info({
        message: $t('page.verification.alreadyVerifiedTip'),
      });
    } else {
      notification.success({
        message: $t('page.verification.verifySuccess'),
      });
    }
    await baseFormApi.resetForm();
    drawerApi.close();
  } catch (error: any) {
    // 业务错误（核销码无效/门店不匹配/未预约/防刷锁定等）展示后端 message
    let msg = error?.message ?? $t('ui.notification.update_failed');
    // F-5：非主办方（店员）遇门店不匹配，追加引导联系主办方强制核销
    if (!isMainOrganizer && msg.includes('不匹配')) {
      msg = `${msg}。如受试者确已到店，请联系主办方强制核销。`;
    }
    notification.error({ message: msg });
  } finally {
    setLoading(false);
  }
}

// 正常核销
function onConfirm() {
  doVerify(false);
}

// 强制核销（二次确认；门店不匹配跑错店场景）
function onForceVerify() {
  Modal.confirm({
    title: $t('page.verification.forceVerify'),
    content: $t('page.verification.forceConfirm'),
    onOk: () => doVerify(true),
  });
}
</script>

<template>
  <Drawer :title="$t('menu.verification.moduleName')">
    <BaseForm />
    <template #footer>
      <a-space>
        <a-button @click="drawerApi.close()">
          {{ $t('ui.button.cancel') }}
        </a-button>
        <a-button
          v-access:role="['sys:platform_admin', 'sys:tenant_manager']"
          type="primary"
          danger
          @click="onForceVerify"
        >
          {{ $t('page.verification.forceVerify') }}
        </a-button>
        <a-button type="primary" @click="onConfirm">
          {{ $t('menu.verification.moduleName') }}
        </a-button>
      </a-space>
    </template>
  </Drawer>
</template>
