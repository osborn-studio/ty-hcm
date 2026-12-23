<!--
  医生端耳镜检查录入页面（计划 367700 任务 0011 建；计划 203834 任务 0013 改造）
  耳镜检查结果录入（按本场次测试组合动态渲染）+ 图片上传 + 耳镜 PDF 报告存档

  改造缘由：原表单为六个硬编码下拉框，选项值与 TST 条目目录毫无对应关系，
  且 items 从未组装、comboId 恒传 0——保存必被后端以 400「comboId 必填」拒收，
  医生录入的结论永远进不了库。现改为由服务端下发本场次条目定义动态渲染。
-->
<script setup lang="ts">
import type { UploadFile } from 'ant-design-vue';

import type { EntryComboItem } from '../../_shared/test-entry/helpers';

import { computed, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { Icon } from '@iconify/vue';
import { message } from 'ant-design-vue';

import {
  OTOSCOPY_PDF_MAX_SIZE,
  uploadOtoscopyReport,
  useGetDoctorSubject,
  useListOtoscopyReports,
  useSaveDoctorTestResults,
} from '#/api';

import { useSubjectTestEntry } from '../../_shared/test-entry/use-subject-entry';
import DoctorSubjectCard from '../components/DoctorSubjectCard.vue';

// 耳科检查测试类型编码（TST 目录内置类型，服务端据此过滤本场次条目）
const EAR_EXAM_TYPE_CODE = 'EAR_EXAM';

const route = useRoute();
const router = useRouter();

// 受试者 ID
const subjectId = computed(() => Number(route.params.subjectId));
const { data: subject, isPending: subjectLoading } = useGetDoctorSubject({
  id: subjectId.value,
});

// 受试者不存在
const subjectNotFound = computed(() => {
  return !subjectLoading.value && subjectId.value > 0 && !subject.value;
});

// —— 检查项目：按本场次绑定组合动态渲染（计划 203834 任务 0013）——

// 条目定义/回填/校验/组装全链走共享组合式（与言语页同源，计划 203834 任务 0014）
const {
  collectSaveItems,
  comboId,
  emptyItemsText,
  entryItems,
  itemsLoading,
  model,
} = useSubjectTestEntry(subjectId, EAR_EXAM_TYPE_CODE);

// ENUM 条目的下拉选项（取条目目录定义，值为服务端校验锚点）
function enumOptions(def: EntryComboItem) {
  return (def.item?.enumOptions ?? []).map((o) => ({
    label: o.label,
    value: o.value,
  }));
}

// —— 耳镜图片上传（既有能力，保持不变）——
const fileList = ref<UploadFile[]>([]);
const previewVisible = ref(false);
const previewImage = ref('');

function beforeUpload(file: File) {
  // 校验文件类型
  const isImage = file.type.startsWith('image/');
  if (!isImage) {
    message.error('只能上传图片文件（jpg/png/jpeg）');
    return false;
  }
  // 校验文件大小（限制 10MB）
  const isLt10M = file.size / 1024 / 1024 < 10;
  if (!isLt10M) {
    message.error('图片大小不能超过 10MB');
    return false;
  }
  return true;
}

function handlePreview(file: UploadFile) {
  previewImage.value = file.url || file.thumbUrl || '';
  previewVisible.value = true;
}

// —— 耳镜 PDF 报告（计划 203834 任务 0009）——

// 存档列表（subjectId 变化自动重查）
const { data: otoscopyReportsData, refetch: refetchOtoscopyReports } =
  useListOtoscopyReports(computed(() => ({ subjectId: subjectId.value })));
const otoscopyReports = computed(() => otoscopyReportsData.value?.items ?? []);
const pdfUploading = ref(false);

const otoscopyReportColumns = [
  { title: '文件名', dataIndex: 'fileName', key: 'fileName' },
  { title: '页数', dataIndex: 'pageCount', key: 'pageCount', width: 80 },
  { title: '大小', dataIndex: 'fileSize', key: 'fileSize', width: 110 },
  { title: '上传时间', dataIndex: 'createdAt', key: 'createdAt', width: 190 },
  { title: '操作', key: 'action', width: 90 },
];

// 上传前校验并直传（返回 false 阻止 a-upload 自行上传，改由本函数走 multipart 通道）
function beforePdfUpload(file: File) {
  // 扩展名/类型校验：与后端魔数校验双保险，先在前端拦下明显不符的
  const isPdf =
    file.type === 'application/pdf' || file.name.toLowerCase().endsWith('.pdf');
  if (!isPdf) {
    message.error('仅支持 PDF 文件');
    return false;
  }
  // 体积校验：与后端 10MB 上限一致，超限不发请求
  if (file.size > OTOSCOPY_PDF_MAX_SIZE) {
    message.error('文件超过 10MB 上限');
    return false;
  }
  doUploadPdf(file);
  return false;
}

// 执行上传并刷新历史列表
async function doUploadPdf(file: File) {
  pdfUploading.value = true;
  try {
    await uploadOtoscopyReport(subjectId.value, file);
    message.success('耳镜 PDF 上传成功');
    await refetchOtoscopyReports();
  } catch (error: any) {
    // 展示后端返回的业务文案（对齐错误消息优先级 reason > message）
    message.error(error?.message || '上传失败，请重试');
  } finally {
    pdfUploading.value = false;
  }
}

// 字节数转可读大小
function formatFileSize(size?: number): string {
  if (!size) return '—';
  if (size < 1024) return `${size} B`;
  if (size < 1024 * 1024) return `${(size / 1024).toFixed(1)} KB`;
  return `${(size / 1024 / 1024).toFixed(2)} MB`;
}

// 下载存档（后端下发相对路径，拼 API 基址后新窗打开）
function downloadOtoscopyPdf(record: any) {
  if (!record?.downloadUrl) {
    message.warning('该记录暂无下载地址');
    return;
  }
  globalThis.open(
    `${import.meta.env.VITE_GLOB_API_URL}${record.downloadUrl}`,
    '_blank',
  );
}

// —— 保存 ——

const { mutateAsync: saveTestResults } = useSaveDoctorTestResults();
const saving = ref(false);

async function handleSave() {
  // 校验与载荷组装走共享组合式（含未绑组合/未录内容的拦截）
  const { error, items } = collectSaveItems();
  if (error || !items) {
    message.warning(error);
    return;
  }
  saving.value = true;
  try {
    await saveTestResults({
      subjectId: subjectId.value,
      comboId: comboId.value,
      lockVersion: subject.value?.lockVersion ?? 0,
      items,
    });
    message.success('保存成功');
    router.push('/doctor/dashboard');
  } catch (error: any) {
    // 展示后端业务文案（乐观锁冲突/换绑等需要医生看到具体原因）
    message.error(error?.message || '保存失败，请重试');
  } finally {
    saving.value = false;
  }
}
</script>

<template>
  <div class="doctor-otoscopy p-6">
    <!-- 顶部导航 -->
    <div class="mb-6 flex items-center justify-between">
      <a-button type="text" @click="router.back()">
        <Icon icon="mdi:arrow-left" class="mr-2" />
        返回
      </a-button>
      <h2 class="text-xl font-bold">耳镜检查</h2>
      <div></div>
    </div>

    <!-- 受试者信息卡片 -->
    <DoctorSubjectCard
      :loading="subjectLoading"
      :not-found="subjectNotFound"
      :subject="subject"
    />

    <!-- 检查项目：条目定义与选项均来自本场次测试组合，非页面硬编码 -->
    <a-card title="耳镜检查项目" class="mb-6">
      <a-spin v-if="itemsLoading" tip="加载检测条目..." />
      <a-empty
        v-else-if="entryItems.length === 0"
        :description="emptyItemsText"
      />
      <a-form v-else layout="vertical">
        <a-form-item
          v-for="def in entryItems"
          :key="def.item?.id"
          :label="def.item?.name"
        >
          <!-- 控件矩阵：ENUM/NUMBER/TEXT，与后端校验矩阵一一对应 -->
          <a-select
            v-if="def.item?.dataType === 'ENUM'"
            v-model:value="model(def).valueStr"
            :options="enumOptions(def)"
            allow-clear
            placeholder="请选择"
          />
          <a-input-number
            v-else-if="def.item?.dataType === 'NUMBER'"
            v-model:value="model(def).valueNum"
            :addon-after="def.item?.unit || undefined"
            :max="def.item?.valueMax"
            :min="def.item?.valueMin"
            :precision="def.item?.decimals ?? 0"
            class="w-full"
          />
          <a-textarea
            v-else
            v-model:value="model(def).valueStr"
            :maxlength="def.item?.textMaxLen ?? 200"
            :rows="3"
            allow-clear
            placeholder="请输入"
          />
        </a-form-item>
      </a-form>
    </a-card>

    <!-- 图片上传 -->
    <a-card title="耳镜图片（可选）" class="mb-6">
      <a-upload
        v-model:file-list="fileList"
        list-type="picture-card"
        :before-upload="beforeUpload"
        @preview="handlePreview"
      >
        <div v-if="fileList.length < 3">
          <Icon icon="mdi:plus" class="text-2xl" />
          <div class="mt-2">上传</div>
        </div>
      </a-upload>
      <a-modal
        :open="previewVisible"
        :footer="null"
        @cancel="previewVisible = false"
      >
        <img alt="preview" style="width: 100%" :src="previewImage" />
      </a-modal>
    </a-card>

    <!-- 耳镜 PDF 报告（计划 203834 任务 0009）：上传后由 RPT 生成报告时拼接到末尾 -->
    <a-card title="耳镜 PDF 报告" class="mb-6">
      <a-alert
        type="info"
        show-icon
        class="mb-4"
        message="生成检测报告时，将取该受试者最新一份耳镜 PDF 追加到报告末尾。"
        description="若本次上传晚于报告生成时间，需在「检测报告」页重新生成后才会包含耳镜。"
      />
      <a-upload
        :file-list="[]"
        accept="application/pdf,.pdf"
        :before-upload="beforePdfUpload"
      >
        <a-button :loading="pdfUploading">
          <Icon icon="mdi:file-upload-outline" class="mr-1" />
          上传耳镜 PDF
        </a-button>
      </a-upload>

      <!-- 历史存档（时间倒序；重传不覆盖，全部保留留痕） -->
      <a-table
        class="mt-4"
        size="small"
        row-key="id"
        :pagination="false"
        :columns="otoscopyReportColumns"
        :data-source="otoscopyReports"
        :locale="{ emptyText: '暂无耳镜 PDF 报告' }"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'fileSize'">
            {{ formatFileSize(record.fileSize) }}
          </template>
          <template v-else-if="column.key === 'action'">
            <a-button
              type="link"
              size="small"
              @click="downloadOtoscopyPdf(record)"
            >
              下载
            </a-button>
          </template>
        </template>
      </a-table>
    </a-card>

    <!-- 操作按钮 -->
    <div class="flex justify-end gap-4">
      <a-button @click="router.back()">取消</a-button>
      <a-button
        type="primary"
        :loading="saving"
        :disabled="entryItems.length === 0"
        @click="handleSave"
      >
        确认并提交数据
      </a-button>
    </div>
  </div>
</template>

<style scoped>
.doctor-otoscopy {
  min-height: calc(100vh - 64px);
}

/* 修复按钮内 Icon 组件垂直排列问题 */
.ant-btn .iconify {
  display: inline-block !important;
  vertical-align: middle;
}
</style>
