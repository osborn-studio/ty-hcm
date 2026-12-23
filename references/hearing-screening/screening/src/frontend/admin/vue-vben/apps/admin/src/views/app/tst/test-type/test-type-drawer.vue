<script lang="ts" setup>
import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import { enableBoolList, useCreateTestType, useUpdateTestType } from '#/api';

import { bizErrMsg, TST_CODE_REGEX } from '../utils';

const { mutateAsync: createTestType } = useCreateTestType();
const { mutateAsync: updateTestType } = useUpdateTestType();

const data = ref();

// 是否预置类型（编辑态用于锁定 name）
const isPreset = computed(() => !!data.value?.row?.isPreset);

const getTitle = computed(() =>
  data.value?.create
    ? $t('ui.modal.create', { moduleName: $t('page.tst.type.moduleName') })
    : $t('ui.modal.update', { moduleName: $t('page.tst.type.moduleName') }),
);

const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,
  commonConfig: { componentProps: { class: 'w-full' } },
  schema: [
    {
      component: 'Input',
      fieldName: 'name',
      label: $t('page.tst.type.name'),
      rules: 'required',
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
      // 预置类型 name 不可改（编辑态且预置时禁用）
      dependencies: {
        disabled: () => !data.value?.create && isPreset.value,
        triggerFields: ['name'],
      },
    },
    {
      component: 'Input',
      fieldName: 'code',
      label: $t('page.tst.type.code'),
      rules: 'required',
      componentProps: {
        placeholder: 'PURE_TONE',
        allowClear: true,
      },
      // code 建后不可改：编辑态禁用
      dependencies: {
        disabled: () => !data.value?.create,
        triggerFields: ['code'],
      },
    },
    {
      component: 'Textarea',
      fieldName: 'description',
      label: $t('page.tst.type.description'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'InputNumber',
      fieldName: 'sortOrder',
      defaultValue: 1,
      label: $t('ui.table.sortOrder'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'RadioGroup',
      fieldName: 'isEnabled',
      defaultValue: true,
      label: $t('ui.table.status'),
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
    // 表单校验
    const validate = await baseFormApi.validate();
    if (!validate.valid) {
      return;
    }

    setLoading(true);
    const values = await baseFormApi.getValues();

    // 新建态校验 code 字符集（大写锚点格式）
    if (
      data.value?.create &&
      values.code &&
      !TST_CODE_REGEX.test(String(values.code))
    ) {
      notification.error({ message: `${$t('page.tst.type.code')} 格式非法` });
      setLoading(false);
      return;
    }

    // 编辑态剔除 code（Immutable）；预置类型再剔除 name（mask 含 name 即被后端 409）
    const { code: _omitCode, ...rest } = values;
    const updateValues = isPreset.value
      ? (({ name: _omitName, ...others }) => others)(rest)
      : rest;

    try {
      await (data.value?.create
        ? createTestType(values)
        : updateTestType({ id: data.value.row.id, values: updateValues }));

      notification.success({
        message: data.value?.create
          ? $t('ui.notification.create_success')
          : $t('ui.notification.update_success'),
      });
      drawerApi.close();
    } catch (error) {
      // 守卫 409/校验 400 的后端中文文案直出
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
    if (isOpen) {
      data.value = drawerApi.getData<Record<string, any>>();
      // 编辑态回填
      if (data.value?.row !== undefined) {
        baseFormApi.setValues(data.value?.row);
      }
      setLoading(false);
    }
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
