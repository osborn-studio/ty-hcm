<script setup lang="ts">
// 从花名册抽屉内查看员工，每次打开或切换均按原快照重新核对。
import type { DailyQuery, DailyRow } from './roster-daily';

import {
  computed,
  defineAsyncComponent,
  onBeforeUnmount,
  onDeactivated,
  onMounted,
  ref,
  shallowRef,
} from 'vue';
import { useRouter } from 'vue-router';

import { useVbenDrawer } from '@vben/common-ui';
import { $t } from '@vben/locales';

import { personnelFailure, usePersonnel } from '#/api';
import { OsCard, OsNotice } from '#/components/os';

import { DetailAccess } from './detail/access';
import { detailCards } from './detail/cards';
import DocumentState from './detail/document-state.vue';
import Fields from './detail/fields.vue';
import History from './detail/history.vue';
import {
  detailActions,
  detailGroups,
  detailReader,
  documentStatus,
  maskedItem,
  photoRequests,
  postValue,
  probationDue,
  profileActions,
  profileTarget,
  selectCompany,
  selectedDetail,
} from './detail/model';
import NotePanel from './detail/note-panel.vue';
import Photos from './detail/photos.vue';
import Posts from './detail/posts.vue';
import { accessVersion, revealDaily } from './detail/reveal';
import { mergeActions } from './merge/display';
import { localEntry } from './profile/entry';
import { readEntry } from './profile/read';
import RosterBadge from './roster-badge.vue';
import { rememberDaily } from './roster-context';
import { statusMark } from './roster-mark';
import { rosterTarget } from './roster-routes';
import { PersonnelState } from './shared';

import './roster-look.css';

const props = defineProps<{
  query: DailyQuery; // 当前行及查询条件
  today?: string; // 公司业务日期
}>();
const emit = defineEmits<{ close: []; refresh: [] }>();
const t = (key: string) => $t(`personnelDetail.${key}`); // 详情文案
const router = useRouter();
// 在当前详情内按需挂载，避免跳转丢失本次查询与快照。
const ProfilePanel = defineAsyncComponent(() => import('./profile/panel.vue'));
const editing = ref<ReturnType<typeof localEntry>>(); // 资料更正
const MergePanel = defineAsyncComponent(() => import('./merge/panel.vue'));
const active = shallowRef<Awaited<ReturnType<typeof readEntry>>>(); // 原详情重读结果
const merging = ref(''); // 原详情下的合拆办理

const source = shallowRef(props.query); // 本次选中公司的定位
const failure = ref(''); // 详情读取失败
const changed = ref(false); // 快照不再可用
let access: DetailAccess | undefined; // 仅当前员工有一份可见性监听
const reader = detailReader(() => {
  access?.stop();
  access = undefined;
  editing.value = undefined;
  merging.value = '';
  active.value = undefined;
  failure.value = '';
}); // 切换工作时卸载原资料
const { row } = reader;
const { roster } = usePersonnel(close);
const [Drawer, drawer] = useVbenDrawer({
  contentClass: 'bg-background-deep p-0',
  openAutoFocus: true, // 打开后键盘从侧栏里开始走
  onOpenChange(open) {
    if (!open) {
      reader.clear();
      emit('close');
    }
  },
});
const current = computed(
  () => !source.value.day || source.value.day === props.today,
); // 公司当天
const groups = computed(() =>
  detailGroups(row.value ?? {}, $t('personnel.unset')),
); // 获权分组
const companies = computed(() => Object.entries(row.value?.companies ?? {})); // 仅显示获权公司
const footer = computed(() =>
  row.value ? detailActions(row.value, current.value) : [],
); // 办理按钮
const edits = computed(() =>
  row.value ? profileActions(row.value, current.value) : [],
); // 资料动作
const more = computed(() =>
  row.value ? mergeActions(row.value, current.value) : [],
); // 仅展示可用合并入口

const cards = computed(() => detailCards(groups.value)); // 按定稿分到三块
const multiple = computed(() => companies.value.length > 1); // 两家公司任职时按公司切换
const identity = computed(() => documentStatus(row.value ?? {}, 'identity')); // 证件保留与补齐
const bank = computed(() => documentStatus(row.value ?? {}, 'bank')); // 工资卡保留与补齐
const photos = computed(() => photoRequests(row.value ?? {}, source.value)); // 不读取原件
// 后台没返回任何一项时整块不显示，不能写成没有记录。
const hasSensitive = computed(() =>
  Boolean(
    cards.value.sensitive.length > 0 ||
      identity.value ||
      bank.value ||
      photos.value.length > 0 ||
      edits.value.some((key) => ['card', 'identity'].includes(key)),
  ),
);
// 工资始终遮住，有权看并且有内容才会有这一项。
const hasPay = computed(
  () => maskedItem(row.value ?? {}, 'salary') !== undefined,
);
const canRaise = computed(
  () =>
    !multiple.value &&
    row.value?.actions?.includes('pay_change') &&
    hasPay.value &&
    current.value,
); // 改工资要办调薪，两家公司任职的从办理异动进
// 标题下面写主岗所在门店和岗位，没有权限的那项不写。
const place = computed(() => {
  const post = row.value?.posts?.find((item) => item.kind === 'PRIMARY');
  return ['store', 'position']
    .map((key) => post && postValue(post, key, $t('personnel.unset')))
    .filter(Boolean)
    .join(' · ');
});

// 只允许在原页、原查询、原快照内重新定位。
async function read(query = source.value): Promise<DailyRow> {
  return selectedDetail(query, await roster.DetailDaily(query));
}

// 打开期间定时核对权限，变化后先清空再重新读取，查看过的内容一起清掉。
function observeAccess(query: DailyQuery, version?: string) {
  access = new DetailAccess({
    version,
    check: () => accessVersion(roster, query),
    changed: () => void load(query.key, true),
    failed: rejectAccess,
  });
}

// 「查看」只用当前选中公司的定位，切换后旧定位不再使用。
function reveal(item: string) {
  return revealDaily(roster, source.value, item);
}

// 原行定位失效或失权后关闭抽屉，同时刷新名单。网络异常收起原内容并可重试。
function rejectAccess(error: unknown) {
  const code = personnelFailure(error);
  reader.clear();
  if (code === 403 || code === 409 || code === 404 || code === 401) {
    close();
    emit('refresh');
  } else failure.value = t('failed');
}

// 切换时先卸载原始区域，迟到错误不能覆盖下一家公司。
async function load(key?: string, renew = false) {
  if (!key) return;
  const query = selectCompany(props.query, key);
  source.value = query;
  changed.value = false;
  try {
    let version: string | undefined;
    await reader.load(async () => {
      const result = await roster.DetailDaily(query);
      version = result.accessVersion;
      return selectedDetail(query, result);
    });
    if (source.value === query && row.value) observeAccess(query, version);
  } catch (error) {
    if (source.value !== query) return;
    if (renew) return rejectAccess(error);
    changed.value = personnelFailure(error) === 409;
    failure.value = t(changed.value ? 'changed' : 'failed');
  }
}

// 确认关闭后仍停在名册原来的行。
function close() {
  reader.clear();
  drawer.close();
}

// 快照变化时只能先更新名册。
function retry() {
  if (!changed.value) return load(source.value.key);
  close();
  emit('refresh');
}

// 资料和办理入口统一携带选中工作，方法内不保存姓名或工号。
function navigate(kind: string) {
  const selected = row.value;
  if (!selected?.key) return;
  rememberDaily(kind, source.value, selected.key);
  if (more.value.includes(kind) || localEntry(kind, selected))
    return handleEntry(kind, selected.key);
  const target =
    kind === 'move' || kind === 'regularize' || kind === 'exit'
      ? rosterTarget(kind, selected.key)
      : profileTarget(selected, kind);
  close();
  void router.push(target);
}

// 一次性消费与跨页入口相同的名册定位，防止旧详情直接进入办理。
async function handleEntry(kind: string, key: string) {
  const original = source.value;
  try {
    const data = await readEntry(kind, key, roster.DetailDaily);
    if (original !== source.value || !row.value) return;
    active.value = data;
    editing.value = localEntry(kind, data.row);
    if (mergeActions(data.row, current.value).includes(kind))
      merging.value = kind;
    if (!editing.value && !merging.value)
      failure.value = $t('personnelProfile.transfer');
  } catch (error) {
    if (original !== source.value) return;
    changed.value = personnelFailure(error) === 409;
    failure.value = $t(
      changed.value ? 'personnelMerge.reselect' : 'personnelProfile.transfer',
    );
  }
}

onMounted(() => {
  drawer.open();
  void load(source.value.key);
});
onDeactivated(close);
onBeforeUnmount(() => reader.clear());
</script>

<template>
  <Drawer class="w-[1080px] max-w-full" :title="t('title')">
    <template #extra>
      <a-dropdown v-if="more.length > 0">
        <a-button>
          {{ t('more') }} <span class="roster-more">﹀</span>
        </a-button>
        <template #overlay>
          <a-menu>
            <a-menu-item
              v-for="action in more"
              :key="action"
              @click="navigate(action)"
            >
              {{ t(action) }}
            </a-menu-item>
          </a-menu>
        </template>
      </a-dropdown>
    </template>
    <PersonnelState
      :state="failure ? 'failed' : row ? 'ready' : 'loading'"
      :message="failure"
      @retry="retry"
    >
      <div v-if="row" :key="row.key" class="detail-body roster-look">
        <!-- 只向本次获权窗口传递当前工作。 -->
        <MergePanel
          v-if="merging && active"
          :row="active.row"
          :split="merging === 'undoMerge'"
          @close="
            merging = '';
            active = undefined;
          "
          @refresh="
            changed = true;
            retry();
          "
        />
        <ProfilePanel
          v-if="editing && active"
          :entry="editing"
          :row="active.row"
          :today="today"
          :read="active.reload"
          @close="
            editing = undefined;
            active = undefined;
          "
          @refresh="
            changed = true;
            retry();
          "
        />
        <!-- 姓名、岗位和状态放在最上面，打开就知道是谁、现在怎样。 -->
        <header class="detail-head">
          <h2>{{ row.fields?.name || t('title') }}</h2>
          <p>
            <span v-if="place">{{ place }}</span>
            <RosterBadge :mark="statusMark(row.fields?.status)" />
            <span v-if="row.fields?.staffNo">
              {{ t('staffNo') }} {{ row.fields.staffNo }}
            </span>
          </p>
        </header>
        <!-- 到期提醒不改变后端返回的试用期状态。 -->
        <OsNotice v-if="current && probationDue(row, today)" kind="warn">
          {{ t('due') }}
        </OsNotice>
        <div class="detail-columns">
          <div class="detail-main">
            <OsCard
              v-if="multiple || cards.work.length > 0"
              :title="multiple ? t('job') : $t('osRoster.work')"
            >
              <template v-if="multiple">
                <p class="roster-hint">
                  {{
                    $t('personnelDetail.switch', { count: companies.length })
                  }}
                </p>
                <a-tabs :active-key="row.key" @change="load">
                  <a-tab-pane
                    v-for="[key, label] in companies"
                    :key="key"
                    :tab="label || $t('personnel.unset')"
                  />
                </a-tabs>
              </template>
              <Fields
                v-if="cards.work.length > 0"
                :cells="cards.work"
                :reveal="reveal"
                :row="row"
                wide
              />
            </OsCard>
            <Posts :posts="row.posts" />
            <!-- 关闭或换公司自动销毁备注编辑状态。 -->
            <NotePanel
              v-if="row.noteVersion !== undefined"
              :row="row"
              :daily="edits.includes('note') ? row.noteTarget : undefined"
              :read="read"
              @refresh="
                changed = true;
                retry();
              "
            />
          </div>
          <aside class="detail-side">
            <!-- 只挂载有获权内容的区域。 -->
            <OsCard v-if="hasSensitive" :title="$t('osRoster.sensitive')">
              <Fields :cells="cards.sensitive" :reveal="reveal" :row="row">
                <DocumentState
                  v-if="identity"
                  :state="identity"
                  :complete="
                    current &&
                    !!row.actions?.includes('requestIdentity') &&
                    edits.includes('identity')
                  "
                  @open="navigate('identity')"
                />
                <DocumentState
                  v-if="bank"
                  bank
                  :state="bank"
                  :complete="edits.includes('card')"
                  @open="navigate('card')"
                />
                <Photos v-if="photos.length > 0" :photos="photos" />
              </Fields>
              <p v-if="multiple && hasPay" class="roster-hint">
                {{
                  $t('osRoster.company', {
                    company:
                      row.companies?.[row.key ?? ''] || $t('personnel.unset'),
                  })
                }}
              </p>
              <div class="detail-acts">
                <a-button
                  v-if="edits.includes('identity')"
                  type="link"
                  @click="navigate('identity')"
                >
                  {{ t('changeIdentity') }}
                </a-button>
                <a-button
                  v-if="edits.includes('card')"
                  type="link"
                  @click="navigate('card')"
                >
                  {{ t('changeCard') }}
                </a-button>
                <a-popconfirm
                  v-if="canRaise"
                  :title="$t('personnelProfile.salaryHint')"
                  :ok-text="$t('personnelProfile.raise')"
                  :cancel-text="t('close')"
                  @confirm="navigate('move')"
                >
                  <a-button type="link">
                    {{ $t('personnelProfile.salary') }}
                  </a-button>
                </a-popconfirm>
              </div>
            </OsCard>
            <History :events="row.events" />
            <OsCard
              v-if="cards.person.length > 0 || edits.includes('phone')"
              :title="$t('osRoster.facts')"
            >
              <template #extra>
                <a-button
                  v-if="edits.includes('phone')"
                  type="link"
                  @click="navigate('phone')"
                >
                  {{ t('changePhone') }}
                </a-button>
              </template>
              <Fields :cells="cards.person" :reveal="reveal" :row="row" />
            </OsCard>
          </aside>
        </div>
      </div>
    </PersonnelState>
    <template #footer>
      <div class="flex w-full flex-wrap items-center justify-between gap-2">
        <span class="text-muted-foreground">
          <template v-if="row?.key && companies.length > 1">{{
            $t('personnelDetail.current', { company: row.companies?.[row.key] })
          }}</template>
        </span>
        <a-space>
          <a-button @click="close">{{ t('close') }}</a-button>
          <a-button
            v-for="action in footer"
            :key="action"
            :type="action === 'regularize' ? 'primary' : 'default'"
            @click="navigate(action)"
          >
            {{ t(action) }}
          </a-button>
        </a-space>
      </div>
    </template>
  </Drawer>
</template>

<style scoped>
.detail-body {
  display: grid;
  gap: var(--os-s4);
  padding: var(--os-s5);
  line-height: var(--os-lh);

  @media (width <= 760px) {
    padding: var(--os-s4);
  }
}

.detail-head h2 {
  margin: 0;
  font-size: var(--os-t-xl);
  font-weight: var(--os-w-bold);
  line-height: var(--os-lh-tight);
  overflow-wrap: anywhere;
}

.detail-head p {
  display: flex;
  flex-wrap: wrap;
  gap: 2px var(--os-s3);
  align-items: center;
  margin: 2px 0 0;
  color: var(--os-ink-2);
}

/* 左边宽、右边窄。侧栏放不下两栏时右边排到下面。 */
.detail-columns {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 360px;
  gap: var(--os-s4);
  align-items: start;

  @media (width <= 900px) {
    grid-template-columns: minmax(0, 1fr);
  }
}

.detail-main,
.detail-side {
  display: grid;
  gap: var(--os-s4);
  min-width: 0;
}

.detail-acts {
  display: flex;
  flex-wrap: wrap;
  gap: 0 var(--os-s2);
  margin: var(--os-s1) 0 0 calc(var(--os-s1) * -1);
}
</style>
