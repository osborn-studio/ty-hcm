<script lang="ts" setup>
import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  enableBoolList,
  useCreateProblemTag,
  useUpdateProblemTag,
} from '#/api';

const { mutateAsync: createProblemTag } = useCreateProblemTag();
const { mutateAsync: updateProblemTag } = useUpdateProblemTag();

const data = ref();

// PRD §4.3：code 在租户内唯一、建后不可改（后端 .Immutable() + Service 校验）
// 前端编码字符集 + 长度约束：仅小写字母、数字、下划线、连字符，长度 1-50
const CODE_REGEX = /^[a-z0-9_-]{1,50}$/;

const getTitle = computed(() =>
  data.value?.create
    ? $t('ui.modal.create', {
        moduleName: $t('page.que.problemTag.moduleName'),
      })
    : $t('ui.modal.update', {
        moduleName: $t('page.que.problemTag.moduleName'),
      }),
);

const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,
  // 所有表单项共用，可单独在表单内覆盖
  commonConfig: {
    componentProps: {
      class: 'w-full',
    },
  },
  schema: [
    {
      component: 'Input',
      fieldName: 'name',
      label: $t('page.que.problemTag.name'),
      rules: 'required',
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Input',
      fieldName: 'code',
      label: $t('page.que.problemTag.code'),
      rules: 'required',
      help: $t('page.que.problemTag.codeTip'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
      // code 建后不可改：编辑态禁用（参照 user-drawer.vue dependencies 写法）
      dependencies: {
        disabled: () => !data.value?.create,
        triggerFields: ['code'],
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
      label: $t('page.que.problemTag.isEnabled'),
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
    // 校验输入的数据
    const validate = await baseFormApi.validate();
    if (!validate.valid) {
      return;
    }

    setLoading(true);

    // 获取表单数据
    const values = await baseFormApi.getValues();

    // 新建态额外校验 code 字符集（编辑态 code 不可改，跳过）
    if (
      data.value?.create &&
      values.code &&
      !CODE_REGEX.test(String(values.code))
    ) {
      notification.error({
        message: $t('page.que.problemTag.text.codeInvalid'),
      });
      setLoading(false);
      return;
    }

    // 编辑态剔除 code：code 建后不可改，否则 makeUpdateMask 含 code → 后端 400
    const { code: _omitCode, ...updateValues } = values;

    try {
      await (data.value?.create
        ? createProblemTag(values)
        : updateProblemTag({
            id: data.value.row.id,
            values: updateValues,
          }));

      notification.success({
        message: data.value?.create
          ? $t('ui.notification.create_success')
          : $t('ui.notification.update_success'),
      });
    } catch {
      notification.error({
        message: data.value?.create
          ? $t('ui.notification.create_failed')
          : $t('ui.notification.update_failed'),
      });
    } finally {
      drawerApi.close();
      setLoading(false);
    }
  },

  onOpenChange(isOpen: boolean) {
    if (isOpen) {
      // 获取传入的数据
      data.value = drawerApi.getData<Record<string, any>>();

      // 编辑态为表单赋值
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
