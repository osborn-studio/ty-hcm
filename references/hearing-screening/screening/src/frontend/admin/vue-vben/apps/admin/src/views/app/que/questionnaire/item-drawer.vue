<script lang="ts" setup>
import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  enableBoolList,
  fetchListProblems,
  PaginationQuery,
  useCreateQuestionnaireItem,
  useUpdateQuestionnaireItem,
} from '#/api';

// 创建/更新 hook（C2-1：create 裸 values 契约；update { id, questionnaireId, values }）
const { mutateAsync: createQuestionnaireItem } = useCreateQuestionnaireItem();
const { mutateAsync: updateQuestionnaireItem } = useUpdateQuestionnaireItem();

// 抽屉传入数据：create/questionnaireId/row，以及 mountedProblemIds（已挂载题目，挂载下拉过滤）
const data = ref<{
  create?: boolean;
  mountedProblemIds?: number[];
  questionnaireId?: number;
  row?: any;
}>({});

const getTitle = computed(() =>
  data.value?.create
    ? $t('ui.modal.create', { moduleName: $t('page.que.editor.item') })
    : $t('ui.modal.update', { moduleName: $t('page.que.editor.item') }),
);

// overrideConfig 允许的 JSON 键与 multiSelectAgg 取值（S10-OC 轻校验）
const ALLOWED_CONFIG_KEYS = new Set(['multiSelectAgg', 'weight']);
const ALLOWED_AGG = new Set(['avg', 'max', 'sum']);

const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,
  commonConfig: {
    componentProps: {
      class: 'w-full',
    },
  },
  schema: [
    {
      component: 'ApiSelect',
      fieldName: 'problemId',
      label: $t('page.que.editor.problem'),
      rules: 'selectRequired',
      componentProps: {
        placeholder: $t('ui.placeholder.select'),
        showSearch: true,
        allowClear: true,
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
        // 拉取启用题目，过滤已挂载 problemId（F3-EDITOR-ROBUST：避免必然 409）
        api: async () => {
          const result = await fetchListProblems(
            new PaginationQuery({
              paging: { page: 1, pageSize: 999 },
              formValues: { isEnabled: 'true' },
            }),
          );
          const mounted = data.value.mountedProblemIds ?? [];
          // 编辑态需保留当前行 problemId，避免被过滤掉
          const currentPid = data.value.row?.problemId;
          return (result.items ?? []).filter((p: any) => {
            const pid = Number(p.id);
            if (currentPid !== undefined && pid === Number(currentPid)) {
              return true;
            }
            return !mounted.includes(pid);
          });
        },
        afterFetch: (list: any[]) =>
          list.map((item: any) => ({ label: item.title, value: item.id })),
      },
    },
    {
      component: 'RadioGroup',
      fieldName: 'required',
      label: $t('page.que.editor.required'),
      defaultValue: false,
      rules: 'selectRequired',
      componentProps: {
        optionType: 'button',
        buttonStyle: 'solid',
        class: 'flex flex-wrap',
        options: enableBoolList,
      },
    },
    {
      component: 'InputNumber',
      fieldName: 'sortOrder',
      label: $t('page.que.editor.sortOrder'),
      defaultValue: 1,
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
      },
    },
    {
      component: 'Input',
      fieldName: 'overrideTitle',
      label: $t('page.que.editor.overrideTitle'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Textarea',
      fieldName: 'overrideConfig',
      label: $t('page.que.editor.overrideConfig'),
      componentProps: {
        // S10-OC：示例占位（后端最终权威）
        placeholder: '{"weight":2,"multiSelectAgg":"sum"}',
        allowClear: true,
        rows: 3,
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

    // S10-OC：overrideConfig 非空时轻校验
    const values = await baseFormApi.getValues();
    const cfgTip = validateOverrideConfig(values.overrideConfig);
    if (cfgTip) {
      notification.error({ message: cfgTip });
      return;
    }

    setLoading(true);

    try {
      // C2-1：create 裸 values（去掉 data 包装层，字段平铺）；三元避免 if/else-await
      const itemValues = {
        required: values.required,
        sortOrder: values.sortOrder,
        overrideTitle: values.overrideTitle ?? '',
        overrideConfig: values.overrideConfig ?? '',
      };
      await (data.value.create
        ? createQuestionnaireItem({
            questionnaireId: data.value.questionnaireId!,
            problemId: values.problemId,
            ...itemValues,
          })
        : updateQuestionnaireItem({
            id: Number(data.value.row?.id),
            questionnaireId: data.value.questionnaireId!,
            values: itemValues,
          }));

      notification.success({
        message: data.value.create
          ? $t('page.que.editor.mountSuccess')
          : $t('ui.notification.update_success'),
      });
    } catch (error: any) {
      // F3-QUE08-ERR：读后端 message 分流
      const msg: string =
        error?.response?.data?.message || error?.message || '';
      const tip = resolveItemErrorTip(error, msg, data.value.create);
      notification.error({ message: tip, description: msg });
    } finally {
      drawerApi.close();
      setLoading(false);
    }
  },

  onOpenChange(isOpen: boolean) {
    if (isOpen) {
      openHandler();
    }
  },
});

// 抽屉打开：赋值标量字段、编辑态禁用题目下拉
function openHandler() {
  data.value = drawerApi.getData() ?? {};

  if (data.value.create || !data.value.row) {
    baseFormApi.setValues({ required: false, sortOrder: 1 });
  } else {
    baseFormApi.setValues(data.value.row);
    baseFormApi.setFieldValue('problemId', data.value.row.problemId);
  }

  // 编辑模式下题目不可更改
  baseFormApi.updateSchema([
    {
      fieldName: 'problemId',
      componentProps: { disabled: !data.value.create },
    },
  ]);

  setLoading(false);
}

// overrideConfig 轻校验：JSON 键仅含 weight/multiSelectAgg、agg∈sum|max|avg（S10-OC）
function validateOverrideConfig(raw: any): string {
  if (raw === undefined || raw === null || String(raw).trim() === '') {
    return '';
  }
  let parsed: any;
  try {
    parsed = JSON.parse(String(raw));
  } catch {
    return `${$t('page.que.editor.overrideConfig')}: JSON`;
  }
  if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
    return `${$t('page.que.editor.overrideConfig')}: JSON`;
  }
  for (const key of Object.keys(parsed)) {
    if (!ALLOWED_CONFIG_KEYS.has(key)) {
      return `${$t('page.que.editor.overrideConfig')}: ${key}`;
    }
  }
  if (
    parsed.multiSelectAgg !== undefined &&
    !ALLOWED_AGG.has(parsed.multiSelectAgg)
  ) {
    return `${$t('page.que.editor.overrideConfig')}: multiSelectAgg`;
  }
  return '';
}

// 后端 message 分流提示（F3-QUE08-ERR）
function resolveItemErrorTip(e: any, msg: string, isCreate?: boolean): string {
  let tip = isCreate
    ? $t('ui.notification.create_failed')
    : $t('ui.notification.update_failed');
  if (msg.includes('not available')) {
    tip = $t('page.que.editor.errorProblemNotAvailable');
  } else if (msg.includes('already mounted')) {
    tip = $t('page.que.editor.errorProblemAlreadyMounted');
  } else if (msg.includes('locked') || e?.status === 423) {
    tip = $t('page.que.editor.lockedBanner');
  }
  return tip;
}

function setLoading(loading: boolean) {
  drawerApi.setState({ loading });
}
</script>

<template>
  <Drawer :title="getTitle">
    <BaseForm />
  </Drawer>
</template>
