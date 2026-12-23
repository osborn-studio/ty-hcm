<!--
  医生端受试者识别页面（计划 367700 任务 0007）
  支持三种识别方式：摄像头扫码、扫码枪、手动输入
-->
<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { Icon } from '@iconify/vue';
import { message } from 'ant-design-vue';

import { apiClient } from '#/api/client';
import { useBarcodeScanner } from '#/composables/useBarcodeScanner';

const route = useRoute();
const router = useRouter();

// 从 URL query 获取 activityId（计划 614626）
const activityId = computed(() => {
  const id = route.query.activityId;
  return id ? Number(id) : 0;
});

// 检测类型
const testType = computed(() => (route.params.type as string) || 'audiometry');
const testTypeTitle = computed(() => {
  const titles: Record<string, string> = {
    audiometry: '听阈检测',
    otoscopy: '耳镜检查',
    oae: 'OAE+阻抗检测',
    speech: '言语检测',
    result: '查看病人测试结果',
  };
  return titles[testType.value] || '检测';
});

// 模式切换：scanner（扫码枪）/ camera（摄像头）/ manual（手动输入）
const mode = ref<'camera' | 'manual' | 'scanner'>('scanner'); // 默认扫码枪模式
const subjectNo = ref('');
const scannerInput = ref('');
const resolving = ref(false);
const scannerReady = ref(false);

// 摄像头扫码实例
let html5Qrcode: any = null;

// 扫码枪监听（使用通用配置）
const { startListening, stopListening } = useBarcodeScanner({
  onScan: onBarcodeScan,
  prefix: '', // 可根据实际扫码枪配置添加前缀
  suffix: '', // 扫码枪通常自动附加回车
  maxInterval: 50, // 扫码枪输入速度极快（<50ms/字符）
  minLength: 5, // 最小长度过滤
  enabled: true,
});

// 初始化
onMounted(async () => {
  // 扫码枪模式默认启用
  if (mode.value === 'scanner') {
    startListening();
  } else if (mode.value === 'camera') {
    await initCameraScanner();
  }
});

// 清理
onUnmounted(() => {
  stopListening();
  if (html5Qrcode) {
    html5Qrcode.stop().catch(console.error);
  }
});

// 切换模式
async function switchMode(newMode: 'camera' | 'manual' | 'scanner') {
  // 停止当前模式
  if (mode.value === 'scanner') {
    stopListening();
  } else if (mode.value === 'camera' && html5Qrcode) {
    html5Qrcode.stop().catch(console.error);
    scannerReady.value = false;
  }

  mode.value = newMode;

  // 启动新模式
  if (newMode === 'scanner') {
    startListening();
  } else if (newMode === 'camera') {
    await initCameraScanner();
  }
}

// 扫码枪扫描成功回调
function onBarcodeScan(code: string) {
  console.log('[Scan] 扫码枪识别:', code);
  subjectNo.value = code;
  handleResolve();
}

// 初始化摄像头扫码
async function initCameraScanner() {
  try {
    const { Html5Qrcode } = await import('html5-qrcode');
    html5Qrcode = new Html5Qrcode('qr-scan-area');
    await html5Qrcode.start(
      { facingMode: 'environment' },
      { fps: 10, qrBox: { width: 250, height: 250 } },
      onCameraScanSuccess,
    );
    scannerReady.value = true;
  } catch (error) {
    console.error('摄像头初始化失败', error);
    message.warning('摄像头不可用，请切换到扫码枪或手动输入');
    mode.value = 'scanner';
    startListening();
  }
}

// 摄像头扫码成功回调
function onCameraScanSuccess(decodedText: string) {
  subjectNo.value = decodedText;
  handleResolve();
}

// 扫码枪模式手动输入处理（与手动输入模式共用同一识别实现）
async function handleScannerInput() {
  await resolveAndNavigate(scannerInput.value);
}

// 手动输入模式 / 扫码枪回调统一入口
async function handleResolve() {
  await resolveAndNavigate(subjectNo.value);
}

// 识别受试者并跳转对应检测页（原扫码枪/手动输入两份实现完全重复，此处合并；
// GLOBAL 代码复用红线：相同逻辑出现 2 次以上必须抽取）
async function resolveAndNavigate(rawCode: string) {
  const code = rawCode.trim();
  if (!code) {
    message.warning('请输入受试者ID');
    return;
  }

  resolving.value = true;
  try {
    const result = await apiClient.doctorService.ResolveBySubjectNo({
      subjectNo: code,
    });
    // 后端未命中时返回 subject=nil + 200，据此与「查找失败」（异常分支）区分提示
    // id 缺失同样按未命中处理，避免拼出 /doctor/result/undefined 的死路由
    const subjectId = result.subject?.id;
    if (!subjectId) {
      message.error('未找到该受试者');
      return;
    }
    await bindActivityIfNeeded(result.subject);
    message.success(`识别成功：${code}`);
    navigateToTestPage(subjectId);
  } catch (error) {
    // 网络错误 / 编号格式非法(400) / 服务异常等
    console.error('查找失败', error);
    message.error('查找失败，请重试');
  } finally {
    resolving.value = false;
  }
}

// 受试者尚未绑定活动且当前带 activityId 时补绑（失败不阻断识别流程）
async function bindActivityIfNeeded(subject: any) {
  if (activityId.value <= 0 || subject.activityId) {
    return;
  }
  try {
    await apiClient.doctorService.BindSubjectToActivity({
      subjectId: subject.id,
      activityId: activityId.value,
    });
  } catch (error) {
    console.error('绑定活动失败', error);
  }
}

// 按检测类型跳转（result 走结果页，其余走对应检测录入页）
function navigateToTestPage(subjectId: number) {
  const path =
    testType.value === 'result'
      ? `/doctor/result/${subjectId}`
      : `/doctor/${testType.value}/${subjectId}`;
  router.push(path);
}
</script>

<template>
  <div class="doctor-scan p-6">
    <!-- 顶部导航 -->
    <div class="mb-6 flex items-center justify-between">
      <a-button type="text" @click="router.push('/doctor/dashboard')">
        <Icon icon="mdi:arrow-left" class="mr-2" />
        返回工作台
      </a-button>
      <h2 class="text-xl font-bold">{{ testTypeTitle }}</h2>
      <div></div>
    </div>

    <!-- 主内容区 -->
    <div class="flex justify-center">
      <a-card class="w-[560px]">
        <!-- 模式切换 -->
        <div class="mb-6 flex justify-center gap-4">
          <a-button
            :type="mode === 'scanner' ? 'primary' : 'default'"
            @click="switchMode('scanner')"
          >
            <Icon icon="mdi:barcode-scan" class="mr-1" />
            扫码枪
          </a-button>
          <a-button
            :type="mode === 'camera' ? 'primary' : 'default'"
            @click="switchMode('camera')"
          >
            <Icon icon="mdi:camera" class="mr-1" />
            摄像头
          </a-button>
          <a-button
            :type="mode === 'manual' ? 'primary' : 'default'"
            @click="switchMode('manual')"
          >
            <Icon icon="mdi:keyboard" class="mr-1" />
            手动输入
          </a-button>
        </div>

        <!-- 扫码枪模式 -->
        <div v-if="mode === 'scanner'" class="text-center">
          <div class="mb-6">
            <Icon icon="mdi:barcode-scan" class="text-6xl text-green-600" />
          </div>
          <p class="mb-2 text-lg font-medium text-gray-600">扫码枪已就绪</p>
          <p class="mb-4 text-gray-500">
            请直接使用扫码枪扫描受试者手腕上的条码
          </p>
          <div class="mb-4 rounded-lg border border-green-200 bg-green-50 p-4">
            <div class="flex items-center justify-center gap-2 text-green-700">
              <Icon icon="mdi:check-circle" class="text-xl" />
              <span class="font-medium">监听中...</span>
            </div>
            <p class="mt-2 text-sm text-green-600">
              扫码枪扫描后将自动识别受试者
            </p>
          </div>

          <!-- 手动输入备选 -->
          <div class="mt-6 border-t border-gray-200 pt-6">
            <p class="mb-3 text-sm text-gray-500">
              如无扫码枪，可手动输入受试者ID
            </p>
            <a-input
              v-model:value="scannerInput"
              placeholder="输入受试者ID（如 HS-82739104）"
              size="large"
              @press-enter="handleScannerInput"
              class="mx-auto w-64"
              allow-clear
            />
          </div>

          <a-alert
            message="提示"
            description="扫码枪将作为键盘设备输入，请确保扫码枪已连接并正常工作"
            type="info"
            show-icon
            class="mt-4"
          />
        </div>

        <!-- 摄像头模式 -->
        <div v-if="mode === 'camera'" class="text-center">
          <p class="mb-4 text-gray-500">
            请将受试者手腕上的唯一ID二维码放入识别框内
          </p>
          <div
            id="qr-scan-area"
            class="relative mx-auto h-72 w-72 overflow-hidden rounded-2xl border-4 border-orange-400 bg-gray-50"
          >
            <div
              v-if="!scannerReady"
              class="absolute inset-0 flex items-center justify-center text-gray-400"
            >
              <Icon icon="mdi:qrcode-scan" class="text-6xl" />
            </div>
          </div>
          <p class="mt-4 text-sm text-gray-400">
            如无法扫描，请切换到扫码枪或手动输入
          </p>
        </div>

        <!-- 手动输入模式 -->
        <div v-if="mode === 'manual'">
          <p class="mb-4 text-center text-gray-500">
            若无法扫描，请手动输入二维码下方的 ID 编号
          </p>
          <a-form layout="vertical">
            <a-form-item label="受试者ID">
              <a-input
                v-model:value="subjectNo"
                placeholder="请输入受试者ID（如 HS-82739104）"
                class="font-mono text-lg"
                size="large"
                @press-enter="handleResolve"
              />
            </a-form-item>
          </a-form>
          <div class="mt-6 flex gap-3">
            <a-button @click="switchMode('scanner')">返回扫码枪</a-button>
            <a-button
              type="primary"
              class="flex-[2]"
              :loading="resolving"
              @click="handleResolve"
            >
              确认并进入
            </a-button>
          </div>
        </div>
      </a-card>
    </div>
  </div>
</template>

<style scoped>
.doctor-scan {
  min-height: calc(100vh - 64px);
}

/* 修复按钮内 Icon 组件垂直排列问题 */
.ant-btn .iconify {
  display: inline-block !important;
  vertical-align: middle;
}
</style>
