<script lang="ts" setup>
import { ref } from 'vue';

import { useVbenModal } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { useDebounceFn } from '@vueuse/core';
import { notification } from 'ant-design-vue';

import { useVbenForm } from '#/adapter/form';
import {
  type screeningservicev1_DeviceFile as DeviceFile,
  fetchDatSubject,
  fetchListDatSessions,
  fetchListDatSubjects,
  PaginationQuery,
  useAssociateDeviceFile,
} from '#/api';

const row = ref<DeviceFile>();

const { mutateAsync: associateDeviceFile } = useAssociateDeviceFile();

// 场次下拉选项（DAT 场次清单:服务端已按 6 个月窗过滤、开始日期倒序）
async function fetchSessionOptions() {
  const resp = await fetchListDatSessions();
  return (resp.items ?? []).map((s) => ({
    label: `${s.name || s.activityCode}（${s.startDate ?? ''} · ${s.subjectCount ?? 0}人）`,
    value: s.activityCode,
  }));
}

// 受试记录下拉选项:场次必填契约,未选场次返回空;keyword 走服务端前缀 OR 检索(HS号/姓名/手机号)
async function fetchSubjectOptions(params?: {
  activityCode?: string;
  keyword?: string;
}) {
  const code = params?.activityCode ?? '';
  // 场次未定:不发请求(列表接口场次参数必填)
  if (!code) return [];
  const formValues: Record<string, any> = { activity_code: code };
  // 检索词仅在非空时下发,避免污染 query DSL
  if (params?.keyword) formValues.keyword = params.keyword;
  const resp = await fetchListDatSubjects(
    new PaginationQuery({
      formValues,
      paging: { page: 1, pageSize: 50 },
    }),
  );
  // label = HS号（姓名|待补录）,值为记录 ID(提交载荷沿用既有契约)
  return (resp.items ?? []).map((it) => ({
    label: `${it.subjectNo}（${it.name || $t('page.dat.pendingFill')}）`,
    value: it.id,
  }));
}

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
      fieldName: 'activityCode',
      label: $t('page.deviceFile.associate.session'),
      componentProps: {
        allowClear: false,
        api: fetchSessionOptions,
        filterOption: (input: string, option: any) =>
          String(option?.label ?? '')
            .toLowerCase()
            .includes(input.toLowerCase()),
        onChange: (v: any) => handleSessionChange(String(v ?? '')),
        placeholder: $t('ui.placeholder.select'),
        showSearch: true,
      },
      rules: 'selectRequired',
    },
    {
      component: 'ApiSelect',
      fieldName: 'subjectRecordId',
      label: $t('page.deviceFile.associate.subjectRecord'),
      componentProps: {
        api: fetchSubjectOptions,
        // 服务端检索:关闭本地过滤,输入触发 keyword 重查
        filterOption: false,
        immediate: false,
        onSearch: (kw: string) => handleSubjectSearch(kw),
        params: { activityCode: '', keyword: '' },
        placeholder: $t('page.deviceFile.associate.subjectPlaceholder'),
        showSearch: true,
      },
      rules: 'selectRequired',
    },
  ],
});

// 受试记录项检索参数替换:ApiComponent 对 params 深比较,同引用不重查,必须整体换新对象
function updateSubjectParams(activityCode: string, keyword: string) {
  baseFormApi.updateSchema([
    {
      componentProps: { params: { activityCode, keyword } },
      fieldName: 'subjectRecordId',
    },
  ]);
}

// 切换场次:清空已选记录并按新场次重查选项
function handleSessionChange(code: string) {
  baseFormApi.setValues({ subjectRecordId: undefined });
  updateSubjectParams(code ?? '', '');
}

// 受试记录远程检索防抖执行体(300ms,服务端过滤)
const debouncedSubjectSearch = useDebounceFn(async (keyword: string) => {
  const values = await baseFormApi.getValues();
  updateSubjectParams(values.activityCode ?? '', keyword);
}, 300);

// 检索入口(函数声明供 schema 提前引用)
function handleSubjectSearch(keyword: string) {
  debouncedSubjectSearch(keyword);
}

// 表单清空(首次关联/回填失败共用)
function resetSelector() {
  baseFormApi.setValues({
    activityCode: undefined,
    subjectRecordId: undefined,
  });
  updateSubjectParams('', '');
}

// 改绑回填:按文件当前关联记录反查场次与 HS 号,精确圈中当前选项;失败降级空表单
async function prefillFromCurrent() {
  const sid = row.value?.subjectRecordId;
  if (!sid) {
    resetSelector();
    return;
  }
  try {
    const subject = await fetchDatSubject(Number(sid));
    baseFormApi.setValues({
      activityCode: subject.activityCode,
      subjectRecordId: subject.id,
    });
    // 以当前记录 HS 号作为初始检索词,保证回显选项命中(不受首页 50 条限制)
    updateSubjectParams(subject.activityCode ?? '', subject.subjectNo ?? '');
  } catch {
    // 记录已不存在等异常:保留空表单由用户重选
    resetSelector();
  }
}

const [Modal, modalApi] = useVbenModal({
  onCancel() {
    modalApi.close();
  },

  async onConfirm() {
    const validate = await baseFormApi.validate();
    if (!validate.valid) {
      return;
    }

    setLoading(true);
    const values = await baseFormApi.getValues();

    try {
      await associateDeviceFile({
        id: row.value?.id as number,
        subjectRecordId: Number(values.subjectRecordId),
      });
      notification.success({
        message: $t('page.deviceFile.associate.success'),
      });
      modalApi.close();
    } catch (error: any) {
      // 后端 400 业务文案（如"当前状态不可关联，请先完成解析"）直接 toast（契约 §1.2）
      notification.error({
        message: error?.message ?? $t('ui.notification.operation_failed'),
      });
    } finally {
      setLoading(false);
    }
  },

  onOpenChange(isOpen: boolean) {
    if (isOpen) {
      row.value = modalApi.getData<{ row: DeviceFile }>()?.row;
      // 已关联行改绑回填,首次关联清空(异步预填不阻塞弹窗打开)
      prefillFromCurrent();
      setLoading(false);
    }
  },
});

function setLoading(loading: boolean) {
  modalApi.setState({ confirmLoading: loading });
}
</script>

<template>
  <Modal :title="$t('page.deviceFile.associate.title')">
    <!-- 受试记录选择器:先选场次(列表契约场次必填),再远程检索受试记录 -->
    <BaseForm />
  </Modal>
</template>
