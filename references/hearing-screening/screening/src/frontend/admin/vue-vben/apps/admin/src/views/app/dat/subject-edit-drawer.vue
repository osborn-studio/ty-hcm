<script lang="ts" setup>
import type { screeningservicev1_SubjectRecord as SubjectRecord } from '#/api';

import dayjs from 'dayjs';
import { ref } from 'vue';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  datGenderList,
  datJourneyStatusToColor,
  datJourneyStatusToName,
  fetchDatSubjectPlain,
  useUpdateDatSubject,
} from '#/api';
import { bizErrMsg } from '#/utils/biz-error';

// 基础信息编辑抽屉（DAT-03）：明文详情预填（服务端写数据访问审计）+ 5 字段白名单
// + updateMask 仅含变化字段 + lockVersion 乐观锁（409 自动重载最新数据，不自动合并）。
const { mutateAsync: updateSubject } = useUpdateDatSubject();

// 当前编辑实体（预填基线，diff 与乐观锁版本来源）
const entity = ref<SubjectRecord>();

// 回访三态哨兵值（RadioGroup 无法承载 undefined）
const FOLLOW_UNKNOWN = 'UNKNOWN';

const [BaseForm, baseFormApi] = useVbenForm({
  commonConfig: { componentProps: { class: 'w-full' } },
  schema: [
    {
      component: 'Input',
      componentProps: {
        allowClear: true,
        maxlength: 50,
        placeholder: $t('ui.placeholder.input'),
      },
      fieldName: 'name',
      label: $t('page.dat.name'),
    },
    {
      component: 'InputNumber',
      componentProps: { max: 150, min: 0, precision: 0 },
      fieldName: 'age',
      label: $t('page.dat.age'),
    },
    {
      component: 'RadioGroup',
      componentProps: {
        buttonStyle: 'solid',
        options: datGenderList,
        optionType: 'button',
      },
      fieldName: 'gender',
      label: $t('page.dat.gender'),
    },
    {
      component: 'Input',
      componentProps: {
        allowClear: true,
        maxlength: 11,
        placeholder: $t('ui.placeholder.input'),
      },
      fieldName: 'phone',
      label: $t('page.dat.phone'),
    },
    {
      component: 'RadioGroup',
      componentProps: {
        buttonStyle: 'solid',
        options: [
          { label: $t('enum.dat.acceptFollowUp.YES'), value: true },
          { label: $t('enum.dat.acceptFollowUp.NO'), value: false },
          {
            label: $t('page.dat.editDrawer.unknownOption'),
            value: FOLLOW_UNKNOWN,
          },
        ],
        optionType: 'button',
      },
      fieldName: 'acceptFollowUp',
      label: $t('page.dat.acceptFollowUp'),
    },
  ],
  showDefaultActions: false,
});

// 明文预填（编辑抽屉专用路由；409 冲突后也走此函数重载）
async function loadEntity(id: number) {
  entity.value = await fetchDatSubjectPlain(id);
  baseFormApi.setValues({
    acceptFollowUp: entity.value.acceptFollowUp ?? FOLLOW_UNKNOWN,
    age: entity.value.age,
    gender: entity.value.gender ?? 'UNKNOWN',
    name: entity.value.name ?? '',
    phone: entity.value.phone ?? '',
  });
}

// 前端校验（镜像服务端文案；后端兜底）
function validateValues(values: Record<string, any>): null | string {
  const name = String(values.name ?? '').trim();
  if ([...name].length > 50) return $t('page.dat.editDrawer.nameTooLong');
  const phone = String(values.phone ?? '').trim();
  if (phone && !/^1\d{10}$/.test(phone)) {
    return $t('page.dat.editDrawer.phoneInvalid');
  }
  return null;
}

// 与预填基线 diff：仅变化字段进 values/updateMask（三态回访哨兵还原为 undefined）
function diffValues(values: Record<string, any>): Record<string, any> {
  const base = entity.value ?? {};
  const out: Record<string, any> = {};
  const name = String(values.name ?? '').trim();
  if (name !== (base.name ?? '')) out.name = name;
  if (values.age !== base.age) out.age = values.age ?? undefined;
  if (values.gender !== (base.gender ?? 'UNKNOWN')) out.gender = values.gender;
  const phone = String(values.phone ?? '').trim();
  if (phone !== (base.phone ?? '')) out.phone = phone;
  const accept =
    values.acceptFollowUp === FOLLOW_UNKNOWN
      ? undefined
      : values.acceptFollowUp;
  if (accept !== base.acceptFollowUp) out.acceptFollowUp = accept;
  return out;
}

const [Drawer, drawerApi] = useVbenDrawer({
  onCancel() {
    drawerApi.close();
  },
  async onConfirm() {
    const values = await baseFormApi.getValues();
    // 格式校验（长度/手机号）
    const invalid = validateValues(values);
    if (invalid) {
      notification.error({ message: invalid });
      return;
    }
    // 仅提交变化字段（updateMask 语义）
    const changed = diffValues(values);
    if (Object.keys(changed).length === 0) {
      drawerApi.close();
      return;
    }
    setLoading(true);
    try {
      await updateSubject({
        id: entity.value?.id ?? 0,
        lockVersion: entity.value?.lockVersion ?? 0,
        values: changed,
      });
      notification.success({ message: $t('ui.notification.update_success') });
      drawerApi.close();
    } catch (error: any) {
      // 409 版本冲突：文案直出并自动重载最新数据（不自动合并，契约红线）
      notification.error({
        message: bizErrMsg(error, $t('ui.notification.update_failed')),
      });
      await loadEntity(entity.value?.id ?? 0);
    } finally {
      setLoading(false);
    }
  },
  async onOpenChange(isOpen: boolean) {
    if (isOpen) {
      const data = drawerApi.getData<{ id: number }>();
      setLoading(true);
      try {
        await loadEntity(data?.id ?? 0);
      } finally {
        setLoading(false);
      }
    }
  },
});

// 抽屉 loading 统一走 drawerApi
function setLoading(loading: boolean) {
  drawerApi.setState({ loading });
}

// 时间格式化（非网格场景 dayjs 格式化，对齐 DEV 详情抽屉先例）
function formatDateTime(value: any): string {
  return value ? dayjs(value).format('YYYY-MM-DD HH:mm:ss') : '—';
}
</script>

<template>
  <Drawer :title="$t('page.dat.editDrawer.title')">
    <!-- 只读头：编号/状态/签到时间（不可编辑项可见无入口，状态仅流程动作驱动） -->
    <a-descriptions :column="1" bordered class="mb-4" size="small">
      <a-descriptions-item :label="$t('page.dat.subjectNo')">
        {{ entity?.subjectNo }}
      </a-descriptions-item>
      <a-descriptions-item :label="$t('page.dat.journeyStatus')">
        <a-tag :color="datJourneyStatusToColor(entity?.journeyStatus)">
          {{ datJourneyStatusToName(entity?.journeyStatus) }}
        </a-tag>
      </a-descriptions-item>
      <a-descriptions-item :label="$t('page.dat.createdAt')">
        {{ formatDateTime(entity?.createdAt) }}
      </a-descriptions-item>
    </a-descriptions>
    <BaseForm />
  </Drawer>
</template>
