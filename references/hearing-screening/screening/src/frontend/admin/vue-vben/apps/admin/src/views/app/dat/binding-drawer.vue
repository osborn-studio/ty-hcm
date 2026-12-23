<script lang="ts" setup>
import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  fetchListTestCombos,
  PaginationQuery,
  useBindDatSessionCombo,
} from '#/api';
import { bizErrMsg } from '#/utils/biz-error';

// 场次-组合绑定抽屉（支撑能力 DD-04）：仅可选"已发布/非模板/启用"组合；
// 同组合重绑幂等；错误文案（未发布/已锁定/已产生检测数据 409 等）直出服务端 message。
const { mutateAsync: bindCombo } = useBindDatSessionCombo();

const data = ref<{ activityCode: string; currentComboId?: number }>();

const getTitle = computed(() => $t('page.dat.binding.title'));

const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,
  commonConfig: { componentProps: { class: 'w-full' } },
  schema: [
    {
      component: 'ApiSelect',
      fieldName: 'comboId',
      label: $t('page.dat.binding.combo'),
      rules: 'selectRequired',
      componentProps: {
        allowClear: true,
        showSearch: true,
        placeholder: $t('page.dat.binding.comboPlaceholder'),
        filterOption: (input: string, option: any) =>
          String(option?.label ?? '')
            .toLowerCase()
            .includes(input.toLowerCase()),
        // 候选=已发布/非模板/启用组合（未发布组合天然不可选，AC-15 前端形态）
        afterFetch: (items: any[]) =>
          (items ?? []).map((item: any) => ({
            label: item.name,
            value: Number(item.id),
          })),
        api: async () => {
          const result = await fetchListTestCombos(
            new PaginationQuery({
              formValues: {
                is_enabled: true,
                is_template: false,
                status: 'PUBLISHED',
              },
            }),
          );
          return result.items ?? [];
        },
      },
    },
  ],
});

const [Drawer, drawerApi] = useVbenDrawer({
  onCancel() {
    drawerApi.close();
  },
  async onConfirm() {
    const validate = await baseFormApi.validate();
    if (!validate.valid) return;
    setLoading(true);
    const values = await baseFormApi.getValues();
    try {
      // 绑定/换绑（服务端校验组合状态与换绑守卫；成功自动补回填该场次已关联设备文件）
      await bindCombo({
        activityCode: data.value?.activityCode ?? '',
        comboId: Number(values.comboId),
      });
      notification.success({ message: $t('page.dat.binding.bindSuccess') });
      drawerApi.close();
    } catch (error: any) {
      // 400/409 守卫文案直出（契约 §3.3/§5）
      notification.error({
        message: bizErrMsg(error, $t('ui.notification.create_failed')),
      });
    } finally {
      setLoading(false);
    }
  },
  onOpenChange(isOpen: boolean) {
    if (isOpen) {
      data.value = drawerApi.getData<{
        activityCode: string;
        currentComboId?: number;
      }>();
      // 换绑时预填当前组合
      baseFormApi.setValues({ comboId: data.value?.currentComboId });
      setLoading(false);
    }
  },
});

// 抽屉 loading 状态统一走 drawerApi
function setLoading(loading: boolean) {
  drawerApi.setState({ loading });
}
</script>

<template>
  <Drawer :title="getTitle">
    <BaseForm />
  </Drawer>
</template>
