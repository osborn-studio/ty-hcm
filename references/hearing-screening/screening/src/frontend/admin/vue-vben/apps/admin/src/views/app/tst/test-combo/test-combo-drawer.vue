<script lang="ts" setup>
import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { enableBoolList, useCreateTestCombo, useUpdateTestCombo } from '#/api';

import { bizErrMsg } from '../utils';

const { mutateAsync: createCombo } = useCreateTestCombo();
const { mutateAsync: updateCombo } = useUpdateTestCombo();

const data = ref();

const getTitle = computed(() =>
  data.value?.create
    ? $t('ui.modal.create', { moduleName: $t('page.tst.combo.moduleName') })
    : $t('ui.modal.update', { moduleName: $t('page.tst.combo.moduleName') }),
);

const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,
  commonConfig: { componentProps: { class: 'w-full' } },
  schema: [
    {
      component: 'Input',
      fieldName: 'name',
      label: $t('page.tst.combo.name'),
      rules: 'required',
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Textarea',
      fieldName: 'description',
      label: $t('page.tst.combo.description'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'RadioGroup',
      fieldName: 'isEnabled',
      label: $t('page.tst.combo.enableStatus'),
      defaultValue: true,
      rules: 'selectRequired',
      componentProps: {
        optionType: 'button',
        buttonStyle: 'solid',
        class: 'flex flex-wrap',
        options: enableBoolList,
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
      // 新建仅名称/说明/启用；编辑走乐观锁 lockVersion 随 data 回传（不入 mask）
      await (data.value?.create
        ? createCombo({
            name: values.name,
            description: values.description ?? '',
            isEnabled: values.isEnabled ?? true,
          })
        : updateCombo({
            id: data.value.row.id,
            lockVersion: data.value.row.lockVersion ?? 0,
            values: {
              name: values.name,
              description: values.description ?? '',
              isEnabled: values.isEnabled ?? true,
            },
          }));
      notification.success({
        message: data.value?.create
          ? $t('ui.notification.create_success')
          : $t('ui.notification.update_success'),
      });
      drawerApi.close();
    } catch (error) {
      notification.error({
        message: bizErrMsg(
          error,
          data.value?.create
            ? $t('ui.notification.create_failed')
            : $t('ui.notification.update_failed'),
        ),
      });
    } finally {
      setLoading(false);
    }
  },
  onOpenChange(isOpen: boolean) {
    if (!isOpen) return;
    data.value = drawerApi.getData<Record<string, any>>();
    if (data.value?.row) {
      baseFormApi.setValues({
        name: data.value.row.name,
        description: data.value.row.description,
        isEnabled: data.value.row.isEnabled ?? true,
      });
    }
    setLoading(false);
  },
});

function setLoading(loading: boolean) {
  drawerApi.setState({ confirmLoading: loading });
}
</script>

<template>
  <Drawer :title="getTitle">
    <BaseForm />
  </Drawer>
</template>
