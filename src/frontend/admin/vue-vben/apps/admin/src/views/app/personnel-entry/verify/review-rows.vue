<script setup lang="ts">
// 原件、识别、填写三方对照。有疑问的排最前，系统比对一致的收进最后一组。
import type { Decision, Drafts, Evidence, Item, View } from './decision';
import type { ReviewLine } from './display';

import { computed, ref, shallowRef, useId } from 'vue';

import { $t } from '@vben/locales';

import { Modal as AModal } from 'ant-design-vue';

import OsCard from '../../../../components/os/os-card.vue';
import OsFacts from '../../../../components/os/os-facts.vue';
import OsIcon from '../../../../components/os/os-icon.vue';
import { classify, eligible } from './decision';
import {
  advice,
  choose,
  field,
  label,
  placeholder,
  reviewRow,
} from './display';
import PassedRows from './passed-rows.vue';
import ReviewRow from './review-row.vue';

const props = defineProps<{
  busy?: boolean; // 受理期间锁住输入
  draft: Drafts; // 由抽屉持有，保存失败仍在
  seen: Evidence; // 原件展示回执
  view: Partial<View>; // 本次核验投影
}>();
const emit = defineEmits<{ retry: [row: Item] }>();
const rows = computed(() => classify(props.view.items));
const pending = computed(() =>
  rows.value.pending.map((item) => reviewRow(item, props.view, props.draft)),
);

// 只有系统判断为一致的才进分组，没有识别结果的照常排在外面。
const consistent = (row: ReviewLine) => row.item.recognitionHint === 'MATCH';
const open = ref(true); // 每项都要人选结论，所以默认展开
const body = useId(); // 展开按钮指向的那一组
const matched = computed(() => pending.value.filter((row) => consistent(row)));
const groups = computed(() => [
  {
    key: 'rest',
    id: undefined,
    shown: true,
    rows: pending.value.filter((row) => !consistent(row)),
  },
  { key: 'matched', id: body, shown: open.value, rows: matched.value },
]);
// 收起后也看得到这一组还差几项结论。
const undecided = computed(
  () => matched.value.filter((row) => !row.data.choice).length,
);

// 补交时列名改为现在的内容，只有退回过的项目才写上次原因。
const supplement = computed(() =>
  pending.value.some((row) => row.item.previousReason),
);
const entered = computed(() => {
  if (supplement.value) return label('after');
  return label(props.view.mode === 'PROXY' ? 'proxyEntered' : 'entered');
});
// 六列表头，补交时首列改叫改动项。
const headers = computed(() => [
  label(supplement.value ? 'changed' : 'item'),
  entered.value,
  label('recognized'),
  label('compare'),
  label('decision'),
  $t('osEntry.verify.noteColumn'),
]);

// 识别有疑问仍通过时，先对照两侧内容并确认人工依据。
const override = shallowRef<ReviewLine>();
const note = ref('');
function select(row: ReviewLine, choice: Decision['choice']) {
  if (choice === 'pass' && advice(row.item, row.data)) {
    note.value = row.data.choice === 'pass' ? (row.data.note ?? '') : '';
    override.value = row;
    return;
  }
  choose(row.data, choice);
}

// 说明不能为空，弹窗取消不改变原核验稿。
function confirm() {
  const row = override.value;
  if (!row || !note.value.trim() || !eligible(row.item, row.data, props.seen))
    return;
  choose(row.data, 'pass');
  row.data.note = note.value.trim();
  override.value = undefined;
  note.value = '';
}

// 已确认他人卡只可退回。
function owner(row: ReviewLine, value: Decision['owner']) {
  const data = row.data;
  data.owner = value;
  if (value === 'other')
    choose(data, row.item.canReturn ? 'return' : undefined);
}

// 弹窗内并列两侧内容，有效期另写入职日期。
const facts = computed(() => {
  const row = override.value;
  if (!row) return [];
  // 只有证件有效期要对照入职日。
  const date = row.key === 'identity.expiry' && props.view.arrangement?.date;
  return [
    { key: 'entered', label: entered.value, value: row.value },
    {
      key: 'recognized',
      label: label('recognized'),
      value: row.recognized || row.text,
    },
    ...(date ? [{ key: 'date', label: label('date'), value: date }] : []),
  ];
});
</script>
<template>
  <OsCard
    v-if="pending.length > 0"
    :title="
      supplement
        ? label('supplement', { count: pending.length })
        : label('verify')
    "
  >
    <p class="review-intro">{{ label('intro') }}</p>
    <table class="review">
      <thead>
        <tr>
          <th v-for="header in headers" :key="header" scope="col">
            {{ header }}
          </th>
        </tr>
      </thead>
      <template v-for="group in groups" :key="group.key">
        <!-- 分组只管展开收起，不带任何结论。 -->
        <tbody v-if="group.id && group.rows.length > 0">
          <tr class="review-group">
            <th :colspan="headers.length" scope="rowgroup">
              <button
                type="button"
                :aria-controls="group.id"
                :aria-expanded="open"
                @click="open = !open"
              >
                <OsIcon name="down" small />
                {{ $t('osEntry.verify.matched', { count: group.rows.length }) }}
              </button>
              <span v-if="undecided">{{
                $t('osEntry.verify.undecided', { count: undecided })
              }}</span>
              <p>{{ $t('osEntry.verify.matchedHint') }}</p>
            </th>
          </tr>
        </tbody>
        <tbody v-if="group.rows.length > 0" v-show="group.shown" :id="group.id">
          <ReviewRow
            v-for="row in group.rows"
            :key="row.key"
            :row="row"
            :view="view"
            :seen="seen"
            :busy="busy"
            :entered="entered"
            @choose="select(row, $event)"
            @owner="owner(row, $event)"
            @retry="emit('retry', row.item)"
          />
        </tbody>
      </template>
    </table>
  </OsCard>
  <AModal
    v-if="override"
    :open="true"
    :title="label('stillPass', { item: field(override.key) })"
    :ok-text="label('passAnyway')"
    :cancel-text="label('goBack')"
    :ok-button-props="{ disabled: !note.trim() }"
    @ok="confirm"
    @cancel="override = undefined"
  >
    <p>{{ advice(override.item, override.data) }}</p>
    <OsFacts class="review-facts" :rows="facts" />
    <div class="review-reason">{{ label('reason') }}</div>
    <a-input
      v-model:value="note"
      aria-required="true"
      :maxlength="500"
      :aria-label="label('reason')"
      :placeholder="placeholder(override.item, override.data)"
    />
    <p class="review-kept">{{ label('kept') }}</p>
  </AModal>
  <PassedRows
    v-if="rows.passed.length > 0"
    :items="rows.passed"
    :view="view"
    :draft="draft"
    :seen="seen"
    :busy="busy"
  />
</template>
<style scoped>
.review-intro,
.review-kept {
  margin: 0 0 var(--os-s2);
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

/* 1024 宽时 18 位证件号码也要排在一行里。 */
.review {
  width: 100%;
  font-size: var(--os-t-md);
  table-layout: fixed;
  border-spacing: 0;
  border-collapse: collapse;
}

/* 手机上每项排成几行，列名改写在内容上方。 */
.review,
.review tbody {
  @media (width <= 760px) {
    display: block;
  }
}

.review thead {
  @media (width <= 760px) {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
  }
}

.review thead th {
  padding: 10px var(--os-s3) 10px 0;
  font-size: var(--os-t-sm);
  font-weight: var(--os-w-medium);
  color: var(--os-ink-2);
  text-align: left;
  border-bottom: var(--os-bw) solid var(--os-line);
}

/* 项目名和比对窄一些，把宽度留给两侧内容和结论。 */
.review thead th:first-child,
.review thead th:nth-child(4) {
  width: 12%;
}

.review-group {
  @media (width <= 760px) {
    display: block;
  }
}

.review-group th {
  padding: var(--os-s3) 0 var(--os-s2);
  font-weight: var(--os-w-normal);
  text-align: left;
  border-bottom: var(--os-bw) solid var(--os-line);

  @media (width <= 760px) {
    display: block;
  }
}

.review-group button {
  display: inline-flex;
  gap: var(--os-s1);
  align-items: center;
  min-height: var(--os-ctl);
  padding: 0;
  margin-right: var(--os-s3);
  font-weight: var(--os-w-bold);
  color: var(--os-ink);
  cursor: pointer;
  background: none;
  border: 0;
}

/* 箭头朝右表示收起。 */
.review-group button[aria-expanded='false'] svg {
  transform: rotate(-90deg);
}

.review-group p {
  margin: 0;
  font-size: var(--os-t-sm);
  color: var(--os-ink-2);
}

.review-facts {
  padding: var(--os-s3);
  background: var(--os-sunken);
  border-radius: var(--os-r-md);
}

.review-reason {
  margin: var(--os-s3) 0 var(--os-s1);
  font-weight: var(--os-w-medium);
}

.review-kept {
  margin: var(--os-s2) 0 0;
}
</style>
