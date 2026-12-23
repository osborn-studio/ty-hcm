<script lang="ts" setup>
import { computed, ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { Modal, notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  dataTypeList,
  enableBoolList,
  entryModeList,
  fetchListTestTypes,
  PaginationQuery,
  sideList,
  useCreateTestItem,
  useUpdateTestItem,
} from '#/api';

import { bizErrMsg, TST_CODE_REGEX } from '../utils';

const { mutateAsync: createTestItem } = useCreateTestItem();
const { mutateAsync: updateTestItem } = useUpdateTestItem();

// 抽屉传入数据
const data = ref();

// 当前数据类型（驱动分支字段显隐；与表单 dataType 同步）
const currentDataType = ref<string>('NUMBER');

// 枚举选项（仅 ENUM）—— _k 仅作行 key，保存时剔除
type EditOption = { _k: number; label: string; value: string };
let optSeq = 0;
const enumOptions = ref<EditOption[]>([]);

// 身份锚点锁定：预置条目 或 被组合引用（refComboCount>0）后，身份字段不可改
const identityLocked = computed(
  () =>
    !data.value?.create &&
    (!!data.value?.row?.isPreset || (data.value?.row?.refComboCount ?? 0) > 0),
);
// 被引用（用于范围改动二次确认）
const referenced = computed(
  () => !data.value?.create && (data.value?.row?.refComboCount ?? 0) > 0,
);

const getTitle = computed(() =>
  data.value?.create
    ? $t('ui.modal.create', { moduleName: $t('page.tst.item.moduleName') })
    : $t('ui.modal.update', { moduleName: $t('page.tst.item.moduleName') }),
);

// 分支判定
const isNumber = computed(() => currentDataType.value === 'NUMBER');
const isEnum = computed(() => currentDataType.value === 'ENUM');

// 数据类型切换：同步分支，重置枚举选项
function onDataTypeChange(val: string) {
  currentDataType.value = val;
  if (val === 'ENUM' && enumOptions.value.length === 0) {
    enumOptions.value = [newOption(), newOption()];
  } else if (val !== 'ENUM') {
    enumOptions.value = [];
  }
}

function newOption(): EditOption {
  return { label: '', value: '', _k: ++optSeq };
}
function addOption() {
  enumOptions.value = [...enumOptions.value, newOption()];
}
function removeOption(index: number) {
  enumOptions.value = enumOptions.value.filter((_, i) => i !== index);
}

const [BaseForm, baseFormApi] = useVbenForm({
  showDefaultActions: false,
  wrapperClass: 'grid-cols-1',
  commonConfig: { componentProps: { class: 'w-full' } },
  schema: [
    // 所属类型（远程拉启用类型）
    {
      component: 'ApiSelect',
      fieldName: 'testTypeId',
      label: $t('page.tst.item.testType'),
      rules: 'selectRequired',
      componentProps: {
        allowClear: true,
        showSearch: true,
        placeholder: $t('ui.placeholder.select'),
        api: async () => {
          const result = await fetchListTestTypes(
            new PaginationQuery({ formValues: { is_enabled: 'true' } }),
          );
          return result.items;
        },
        afterFetch: (list: any[]) =>
          list.map((i) => ({ label: i.name, value: i.id })),
        filterOption: (input: string, option: any) =>
          option.label.toLowerCase().includes(input.toLowerCase()),
      },
    },
    {
      component: 'Input',
      fieldName: 'name',
      label: $t('page.tst.item.name'),
      rules: 'required',
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
    {
      component: 'Input',
      fieldName: 'code',
      label: $t('page.tst.item.code'),
      rules: 'required',
      componentProps: { placeholder: 'PT_500_R', allowClear: true },
      dependencies: {
        disabled: () => !data.value?.create,
        triggerFields: ['code'],
      },
    },
    {
      component: 'Select',
      fieldName: 'dataType',
      label: $t('page.tst.item.dataType'),
      defaultValue: 'NUMBER',
      rules: 'selectRequired',
      componentProps: {
        options: dataTypeList,
        allowClear: false,
        onChange: (val: string) => onDataTypeChange(val),
      },
    },
    {
      component: 'RadioGroup',
      fieldName: 'side',
      label: $t('page.tst.item.side'),
      defaultValue: 'NONE',
      rules: 'selectRequired',
      componentProps: {
        optionType: 'button',
        buttonStyle: 'solid',
        class: 'flex flex-wrap',
        options: sideList,
      },
    },
    {
      component: 'RadioGroup',
      fieldName: 'entryMode',
      label: $t('page.tst.item.entryMode'),
      defaultValue: 'MANUAL',
      rules: 'selectRequired',
      componentProps: {
        optionType: 'button',
        buttonStyle: 'solid',
        class: 'flex flex-wrap',
        options: entryModeList,
      },
    },
    // NUMBER 分支
    {
      component: 'Input',
      fieldName: 'unit',
      label: $t('page.tst.item.unit'),
      componentProps: { placeholder: 'dB HL', allowClear: true },
      dependencies: {
        show: (v: any) => v.dataType === 'NUMBER',
        triggerFields: ['dataType'],
      },
    },
    {
      component: 'InputNumber',
      fieldName: 'valueMin',
      label: $t('page.tst.item.valueMin'),
      componentProps: { class: 'w-full' },
      dependencies: {
        show: (v: any) => v.dataType === 'NUMBER',
        triggerFields: ['dataType'],
      },
    },
    {
      component: 'InputNumber',
      fieldName: 'valueMax',
      label: $t('page.tst.item.valueMax'),
      componentProps: { class: 'w-full' },
      dependencies: {
        show: (v: any) => v.dataType === 'NUMBER',
        triggerFields: ['dataType'],
      },
    },
    {
      component: 'InputNumber',
      fieldName: 'decimals',
      label: $t('page.tst.item.decimals'),
      defaultValue: 0,
      componentProps: { min: 0, max: 2, class: 'w-full' },
      dependencies: {
        show: (v: any) => v.dataType === 'NUMBER',
        triggerFields: ['dataType'],
      },
    },
    // TEXT 分支
    {
      component: 'InputNumber',
      fieldName: 'textMaxLen',
      label: $t('page.tst.item.textMaxLen'),
      defaultValue: 200,
      componentProps: { min: 1, max: 2000, class: 'w-full' },
      dependencies: {
        show: (v: any) => v.dataType === 'TEXT',
        triggerFields: ['dataType'],
      },
    },
    {
      component: 'InputNumber',
      fieldName: 'sortOrder',
      label: $t('ui.table.sortOrder'),
      defaultValue: 0,
      componentProps: { min: 0, class: 'w-full' },
    },
    {
      component: 'RadioGroup',
      fieldName: 'isEnabled',
      label: $t('ui.table.status'),
      defaultValue: true,
      rules: 'selectRequired',
      componentProps: {
        optionType: 'button',
        buttonStyle: 'solid',
        class: 'flex flex-wrap',
        options: enableBoolList,
      },
    },
    {
      component: 'Textarea',
      fieldName: 'remark',
      label: $t('ui.table.remark'),
      componentProps: {
        placeholder: $t('ui.placeholder.input'),
        allowClear: true,
      },
    },
  ],
});

// 校验枚举选项：2~20 项、label≤20、value 格式且同条目唯一
function validateEnumOptions(): boolean {
  if (enumOptions.value.length < 2 || enumOptions.value.length > 20) {
    notification.error({ message: 'ENUM 需 2~20 个选项' });
    return false;
  }
  const seen = new Set<string>();
  for (const o of enumOptions.value) {
    if (!o.label?.trim() || o.label.length > 20) {
      notification.error({ message: '选项文案必填且不超过20字符' });
      return false;
    }
    if (!/^\w{1,50}$/.test(o.value)) {
      notification.error({ message: '选项值格式非法(字母/数字/下划线,1~50)' });
      return false;
    }
    if (seen.has(o.value)) {
      notification.error({ message: `选项值重复: ${o.value}` });
      return false;
    }
    seen.add(o.value);
  }
  return true;
}

// 组装创建 payload（全字段）
function assembleCreate(values: Record<string, any>): Record<string, any> {
  const payload: Record<string, any> = {
    testTypeId: values.testTypeId,
    name: values.name,
    code: values.code,
    dataType: values.dataType,
    side: values.side,
    entryMode: values.entryMode,
    sortOrder: values.sortOrder ?? 0,
    isEnabled: values.isEnabled ?? true,
    remark: values.remark ?? '',
  };
  // 按分支携带
  switch (values.dataType) {
    case 'ENUM': {
      payload.enumOptions = enumOptions.value.map((o) => ({
        label: o.label,
        value: o.value,
      }));

      break;
    }
    case 'NUMBER': {
      payload.unit = values.unit ?? '';
      if (values.valueMin !== undefined && values.valueMin !== null)
        payload.valueMin = values.valueMin;
      if (values.valueMax !== undefined && values.valueMax !== null)
        payload.valueMax = values.valueMax;
      payload.decimals = values.decimals ?? 0;

      break;
    }
    case 'TEXT': {
      payload.textMaxLen = values.textMaxLen ?? 200;

      break;
    }
    // No default
  }
  return payload;
}

// 组装更新 payload（尊重身份锁定：锁定则不送锚点字段，避免 mask 触发 409）
function assembleUpdate(values: Record<string, any>): Record<string, any> {
  const payload: Record<string, any> = {
    sortOrder: values.sortOrder ?? 0,
    isEnabled: values.isEnabled ?? true,
    remark: values.remark ?? '',
  };
  // 未锁定：身份字段可改
  if (!identityLocked.value) {
    payload.testTypeId = values.testTypeId;
    payload.name = values.name;
    payload.dataType = values.dataType;
    payload.side = values.side;
    payload.entryMode = values.entryMode;
    if (values.dataType === 'NUMBER') payload.unit = values.unit ?? '';
  }
  // 范围字段（恒可改，被引用时前置二次确认）
  switch (currentDataType.value) {
    case 'ENUM': {
      // 被引用时后端只允许改 label（value 集合不变），此处整体上送由后端把关
      payload.enumOptions = enumOptions.value.map((o) => ({
        label: o.label,
        value: o.value,
      }));

      break;
    }
    case 'NUMBER': {
      if (values.valueMin !== undefined) payload.valueMin = values.valueMin;
      if (values.valueMax !== undefined) payload.valueMax = values.valueMax;
      payload.decimals = values.decimals ?? 0;

      break;
    }
    case 'TEXT': {
      payload.textMaxLen = values.textMaxLen ?? 200;

      break;
    }
    // No default
  }
  return payload;
}

const [Drawer, drawerApi] = useVbenDrawer({
  onCancel() {
    drawerApi.close();
  },
  async onConfirm() {
    const validate = await baseFormApi.validate();
    if (!validate.valid) return;
    // 被引用条目修改取值范围：二次确认（不影响历史数据）
    if (referenced.value) {
      Modal.confirm({
        title: $t('ui.button.confirm'),
        content: $t('page.tst.item.rangeConfirm'),
        onOk: doSubmit,
      });
      return;
    }
    await doSubmit();
  },
  onOpenChange(isOpen: boolean) {
    if (!isOpen) return;
    data.value = drawerApi.getData<Record<string, any>>();
    const row = data.value?.row;
    const dt = row?.dataType ?? 'NUMBER';
    currentDataType.value = dt;
    // 回填标量字段
    if (row) {
      baseFormApi.setValues({
        testTypeId: row.testTypeId,
        name: row.name,
        code: row.code,
        dataType: dt,
        side: row.side,
        entryMode: row.entryMode,
        unit: row.unit,
        valueMin: row.valueMin,
        valueMax: row.valueMax,
        decimals: row.decimals ?? 0,
        textMaxLen: row.textMaxLen ?? 200,
        sortOrder: row.sortOrder ?? 0,
        isEnabled: row.isEnabled ?? true,
        remark: row.remark ?? '',
      });
      // 枚举选项回填
      enumOptions.value = Array.isArray(row.enumOptions)
        ? row.enumOptions.map((o: any) => ({
            label: o.label,
            value: o.value,
            _k: ++optSeq,
          }))
        : [];
    }
    // 身份锁定接线（预置/被引用禁用锚点字段）
    baseFormApi.updateSchema([
      { fieldName: 'name', componentProps: { disabled: identityLocked.value } },
      {
        fieldName: 'dataType',
        componentProps: { disabled: identityLocked.value },
      },
      { fieldName: 'side', componentProps: { disabled: identityLocked.value } },
      { fieldName: 'unit', componentProps: { disabled: identityLocked.value } },
      {
        fieldName: 'entryMode',
        componentProps: { disabled: identityLocked.value },
      },
      {
        fieldName: 'testTypeId',
        componentProps: { disabled: identityLocked.value },
      },
    ]);
    setLoading(false);
  },
});

function setLoading(loading: boolean) {
  drawerApi.setState({ confirmLoading: loading });
}

// 提交（被引用改范围时二次确认；定义在 drawerApi 之后以满足 no-use-before-define）
async function doSubmit() {
  setLoading(true);
  const values = await baseFormApi.getValues();

  // 新建态校验 code 字符集
  if (
    data.value?.create &&
    values.code &&
    !TST_CODE_REGEX.test(String(values.code))
  ) {
    notification.error({ message: `${$t('page.tst.item.code')} 格式非法` });
    setLoading(false);
    return;
  }
  // ENUM 选项校验
  if (currentDataType.value === 'ENUM' && !validateEnumOptions()) {
    setLoading(false);
    return;
  }

  try {
    await (data.value?.create
      ? createTestItem(assembleCreate(values))
      : updateTestItem({
          id: data.value.row.id,
          values: assembleUpdate(values),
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
}
</script>

<template>
  <Drawer :title="getTitle" class="w-full max-w-[720px]">
    <BaseForm />
    <!-- 枚举选项编辑器（仅 ENUM；被引用/预置时 value 锁定仅可改文案） -->
    <div v-if="isEnum" class="flex items-start pb-6">
      <div
        class="mr-2 w-[100px] flex-shrink-0 pt-1 text-right text-sm leading-6"
      >
        {{ $t('page.tst.item.enumOptions') }}
      </div>
      <div class="w-full">
        <div class="mb-2 flex justify-end">
          <a-button
            size="small"
            type="primary"
            :disabled="identityLocked"
            @click="addOption"
          >
            +
          </a-button>
        </div>
        <div
          v-for="(opt, oi) in enumOptions"
          :key="opt._k"
          class="mb-2 flex items-center gap-2"
        >
          <a-input
            v-model:value="opt.label"
            placeholder="文案"
            :maxlength="20"
            class="flex-1"
          />
          <a-input
            v-model:value="opt.value"
            placeholder="value"
            :maxlength="50"
            :disabled="identityLocked"
            class="w-40"
          />
          <a-button
            danger
            size="small"
            type="link"
            :disabled="identityLocked"
            @click="removeOption(oi)"
          >
            {{ $t('ui.button.delete', { moduleName: '' }) }}
          </a-button>
        </div>
      </div>
    </div>
    <!-- NUMBER 取值范围提示 -->
    <div
      v-if="isNumber && referenced"
      class="pb-4 pl-[108px] text-xs text-orange-500"
    >
      {{ $t('page.tst.item.rangeConfirm') }}
    </div>
  </Drawer>
</template>
