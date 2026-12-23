<script lang="ts" setup>
import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  enableBoolList,
  fetchListQuestionnaires,
  PaginationQuery,
  useCreateQuestionnaire,
} from '#/api';
import { router } from '#/router';

// 新建问卷（壳）：仅 name/description/isTemplate
// 裸 values 契约——createQuestionnaire(values)，0002 内部包 { data }
const { mutateAsync: createQuestionnaire } = useCreateQuestionnaire();

const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,
  commonConfig: {
    componentProps: {
      class: 'w-full',
    },
  },
  schema: [
    {
      component: 'Input',
      fieldName: 'name',
      label: $t('page.que.questionnaire.name'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
      rules: 'required',
    },
    {
      component: 'Textarea',
      fieldName: 'description',
      label: $t('page.que.questionnaire.description'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'RadioGroup',
      fieldName: 'isTemplate',
      label: $t('page.que.questionnaire.isTemplate'),
      defaultValue: false,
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
    // 校验输入（name 必填）
    const validate = await baseFormApi.validate();
    if (!validate.valid) {
      return;
    }

    setLoading(true);

    const values = await baseFormApi.getValues();

    try {
      // Create 约定返回 Empty(void)；若后端实际回传实体则直接取 id
      const result: any = await createQuestionnaire(values);

      // 为空则按 name 反查新 id——name 在(租户, is_template)子集内唯一(AC-08)，
      // 默认按 -created_at 倒序，items[0] 即刚创建者
      let newId = result?.id;
      if (!newId) {
        const found = await fetchListQuestionnaires(
          new PaginationQuery({
            formValues: {
              name: values.name,
              // 后端 ent 过滤键为 snake_case（C9-2）
              is_template: values.isTemplate ?? false,
            },
          }),
        );
        newId = found.items?.[0]?.id;
      }

      notification.success({ message: $t('ui.notification.create_success') });

      drawerApi.close();

      // 跳转问卷编辑器（路由由任务 0004 注册）
      if (newId) {
        router.push(`/que/questionnaire/${newId}/editor`);
      }
    } catch {
      // 同名冲突(AC-08)等错误统一提示
      notification.error({ message: $t('ui.notification.create_failed') });
    } finally {
      setLoading(false);
    }
  },

  onOpenChange(isOpen: boolean) {
    if (isOpen) {
      // 新建壳：每次打开重置为默认值
      baseFormApi.resetForm();
      setLoading(false);
    }
  },
});

function setLoading(loading: boolean) {
  drawerApi.setState({ confirmLoading: loading });
}
</script>

<template>
  <Drawer
    :title="$t('ui.modal.create', { moduleName: $t('page.que.moduleName') })"
  >
    <BaseForm />
  </Drawer>
</template>
