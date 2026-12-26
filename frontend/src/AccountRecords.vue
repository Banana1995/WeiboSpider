<script setup lang="ts">
import LedgerDate from "./LedgerDate.vue";
import LedgerDisclosure from "./LedgerDisclosure.vue";
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from "vue";
import { errorText, query, request, type Account } from "./ledger";
import {
  money,
  recordKind,
  recordPage,
  signedWholeMoney,
  validDay,
  wholeMoney,
  type AccountRecordPage,
} from "./ledgerView";
import { useLedgerRead } from "./useLedgerRead";
import { useLedgerWorkspace } from "./useLedgerWorkspace";
import { appMode } from "./appMode";
import { maskMoney } from "./appPrivacy";

const props = defineProps<{
  account: Account;
  refreshKey: number;
  inSheet?: boolean;
}>();
const emit = defineEmits<{
  edit: [id: string];
  detail: [id: string];
  create: [];
}>();
const workspace = useLedgerWorkspace();
const locked = computed(() =>
  props.inSheet ? workspace.locked.value : workspace.navigationLocked.value,
);
const pageSize = 10;
const rows = reactive(useLedgerRead<AccountRecordPage>());
const totalPages = computed(() =>
  rows.data?.total_count === undefined
    ? null
    : Math.ceil(rows.data.total_count / pageSize),
);
const from = ref("");
const to = ref("");
const showVoided = ref(false);
const filterError = ref("");
const notice = ref("");
const highlighted = ref("");
const page = ref(0);
const cursors = ref([""]);
const table = ref<HTMLDetailsElement>();
const expanded = ref(false);
const filterOpen = ref(false);
const hasActiveFilter = computed(
  () => !!(applied.from || applied.to || applied.status === "all"),
);
const applied = reactive({ from: "", to: "", status: "active" });
let generation = 0;
function toggle() {
  const open = table.value?.open ?? false;
  if (open === expanded.value) return;
  expanded.value = open;
  if (open && !rows.data && !rows.loading) load();
}
function load(cursor = "", index = 0, keep = false) {
  const current = ++generation;
  if (!keep) {
    rows.clear();
    page.value = index;
  }
  const id = props.account.id,
    filters = { ...applied };
  // A page turn keeps the current rows visible so the records box and the page
  // scroll position do not collapse and jump while the next page loads.
  void rows
    .load(async (signal) =>
      recordPage(
        await request<AccountRecordPage>(
          `/accounts/${encodeURIComponent(id)}/records${query({ ...filters, limit: String(pageSize), cursor })}`,
          { signal },
        ),
        id,
        filters.from,
        filters.to,
        filters.status,
        cursor,
      ),
    )
    .then(() => {
      if (current !== generation || rows.error) return;
      if (
        index > 0 &&
        (!rows.data?.items.length ||
          (totalPages.value !== null && index >= totalPages.value))
      ) {
        cursors.value = [""];
        load();
        return;
      }
      if (keep) page.value = index;
    });
}
function filter() {
  if (locked.value) return;
  filterError.value = "";
  if (
    (from.value && !validDay(from.value)) ||
    (to.value && !validDay(to.value)) ||
    (from.value && to.value && from.value > to.value)
  ) {
    filterError.value = "请选择有效的记录起止日期。";
    return;
  }
  Object.assign(applied, {
    from: from.value,
    to: to.value,
    status: showVoided.value ? "all" : "active",
  });
  highlighted.value = "";
  notice.value = "";
  cursors.value = [""];
  load();
}
function reset() {
  from.value = "";
  to.value = "";
  showVoided.value = false;
  filter();
}
function next() {
  const cursor = rows.data?.next_cursor;
  if (locked.value || rows.loading || !cursor) return;
  cursors.value.splice(page.value + 1, Infinity, cursor);
  load(cursor, page.value + 1, true);
}
async function locate(event: { id: string; date: string; accountId: string }) {
  if (
    locked.value ||
    event.accountId !== props.account.id ||
    !validDay(event.date)
  )
    return;
  // Set both before reading so the native toggle cannot replace this lookup.
  expanded.value = true;
  if (table.value) table.value.open = true;
  const current = ++generation;
  from.value = event.date;
  to.value = event.date;
  showVoided.value = false;
  Object.assign(applied, {
    from: event.date,
    to: event.date,
    status: "active",
  });
  rows.clear();
  highlighted.value = "";
  filterError.value = "";
  notice.value = "正在定位这笔记录…";
  const history = [""];
  let foundPage = 0;
  let found = false;
  const id = event.accountId;
  await rows.load(async (signal) => {
    let cursor = "";
    for (let n = 0; n < 100; n++) {
      if (signal.aborted) throw new Error("定位已取消");
      const result = recordPage(
        await request<AccountRecordPage>(
          `/accounts/${encodeURIComponent(id)}/records${query({
            from: event.date,
            to: event.date,
            status: "active",
            limit: String(pageSize),
            cursor,
          })}`,
          { signal },
        ),
        id,
        event.date,
        event.date,
        "active",
        cursor,
      );
      foundPage = n;
      if (result.items.some((r) => r.id === event.id)) {
        found = true;
        return result;
      }
      if (!result.next_cursor) return result;
      cursor = result.next_cursor;
      history.push(cursor);
    }
    throw new Error(
      "当天记录较多，已停止自动定位。请使用记录分页查找，或刷新收益曲线后再试。",
    );
  });
  if (current !== generation || id !== props.account.id) return;
  cursors.value = history;
  page.value = foundPage;
  highlighted.value = found ? event.id : "";
  notice.value = rows.error
    ? "定位未完成。"
    : found
      ? "已定位资金记录，下方仅显示该日记录。"
      : "未找到这笔有效记录，可能已被更改日期或作废。请刷新收益曲线。";
  if (found) {
    await nextTick();
    if (current !== generation || id !== props.account.id || !expanded.value)
      return;
    const row = Array.from(
      table.value?.querySelectorAll<HTMLElement>("[data-record-id]") ?? [],
    ).find((el) => el.dataset.recordId === event.id);
    row?.scrollIntoView({ block: "center", behavior: "auto" });
    row?.focus({ preventScroll: true });
  }
}
function open() {
  expanded.value = true;
  if (table.value) table.value.open = true;
  if (!rows.data && !rows.loading) load();
}
defineExpose({ locate, open });
watch(
  () => props.account.id,
  () => {
    generation++;
    rows.clear();
    expanded.value = Boolean(props.inSheet);
    if (table.value) table.value.open = false;
    from.value = "";
    to.value = "";
    showVoided.value = false;
    Object.assign(applied, { from: "", to: "", status: "active" });
    cursors.value = [""];
    page.value = 0;
    highlighted.value = "";
    notice.value = "";
    filterError.value = "";
    if (props.inSheet) load();
  },
  { immediate: true },
);
watch(
  () => props.refreshKey,
  () => {
    generation++;
    rows.clear();
    cursors.value = [""];
    page.value = 0;
    highlighted.value = "";
    notice.value = "";
    if (expanded.value) load();
  },
);
onBeforeUnmount(() => {
  generation++;
});
</script>

<template>
  <section
    v-if="appMode"
    class="m-records-screen"
    :class="{ 'm-records-in-sheet': inSheet }"
    aria-labelledby="records-title"
    data-test="account-records"
  >
    <header class="m-section-bar">
      <div class="m-section-bar-left">
        <h2 id="records-title" :class="{ 'sr-only': inSheet }">账户记录</h2>
        <span v-if="inSheet" class="m-records-count-caption">
          {{
            rows.data?.total_count !== undefined
              ? `共 ${rows.data.total_count} 条记录`
              : "资金与总资产明细"
          }}
        </span>
        <span
          v-if="rows.loading && rows.data"
          class="lp-spinner lp-record-spinner"
          role="status"
          aria-label="正在读取账户记录"
        />
      </div>
      <div class="m-section-bar-actions">
        <button
          type="button"
          class="m-pill-btn"
          :class="{ 'is-active': filterOpen || hasActiveFilter }"
          :aria-expanded="filterOpen"
          @click="filterOpen = !filterOpen"
        >
          筛选<span v-if="hasActiveFilter" class="m-pill-dot" />
        </button>
      </div>
    </header>

    <form
      v-if="filterOpen"
      class="m-filter-panel"
      @submit.prevent="
        filter();
        filterOpen = false;
      "
    >
      <fieldset :disabled="locked" class="m-filter-fields">
        <label class="m-filter-field"
          ><span>开始日期</span><LedgerDate v-model="from"
        /></label>
        <label class="m-filter-field"
          ><span>结束日期</span><LedgerDate v-model="to"
        /></label>
        <label class="m-filter-check"
          ><input v-model="showVoided" type="checkbox" />显示已作废</label
        >
        <div class="m-filter-btns">
          <button type="button" class="m-btn-ghost" @click="reset">清除</button>
          <button type="submit" class="m-btn-solid">应用筛选</button>
        </div>
      </fieldset>
      <p v-if="filterError" class="lp-error" role="alert">
        {{ filterError }}
      </p>
    </form>

    <p v-if="hasActiveFilter" class="m-active-filter">
      <span>
        {{ applied.from || "不限" }} 至 {{ applied.to || "不限"
        }}{{ applied.status === "all" ? " · 含已作废" : "" }}
      </span>
      <button
        type="button"
        class="lp-text-button"
        :disabled="locked"
        @click="reset"
      >
        清除
      </button>
    </p>
    <p v-if="notice" class="m-active-filter" role="status">{{ notice }}</p>
    <p v-if="rows.loading && !rows.data" class="m-loading-state" role="status">
      正在读取账户记录…
    </p>
    <p v-if="rows.error" class="lp-error" role="alert">
      {{ errorText(rows.error) }}
    </p>

    <div v-if="rows.data?.items.length" class="m-card-list m-record-list">
      <article
        v-for="r in rows.data.items"
        :key="r.id"
        :data-record-id="r.id"
        tabindex="-1"
        class="m-record-item"
        :class="{
          'is-highlighted': highlighted === r.id,
          'is-voided': r.voided,
        }"
      >
        <button
          type="button"
          class="m-record-main"
          :disabled="locked"
          @click="emit('detail', r.id)"
        >
          <span class="m-record-head-row">
            <span class="m-record-top-line">
              <span
                class="m-kind-badge"
                :class="
                  r.flow !== null
                    ? r.flow.startsWith('-')
                      ? 'is-out'
                      : 'is-in'
                    : 'is-asset'
                "
                >{{ recordKind(r) }}</span
              >
              <span class="m-record-date">{{ r.date }}</span>
              <span v-if="r.flow_channel" class="m-record-channel">{{
                r.flow_channel
              }}</span>
              <span v-if="r.voided" class="m-voided-tag">已作废</span>
            </span>
            <span class="m-record-right">
              <strong
                v-if="r.flow !== null"
                class="m-record-primary"
                :class="r.flow.startsWith('-') ? 'stock-loss' : 'stock-gain'"
              >
                {{ maskMoney(signedWholeMoney(r.reporting?.flow ?? r.flow)) }}
              </strong>
              <strong v-else class="m-record-primary">
                {{
                  maskMoney(
                    wholeMoney(r.reporting?.total_assets ?? r.total_assets),
                  )
                }}
              </strong>
              <span class="m-record-secondary">
                <template v-if="r.reporting"
                  >{{ account.currency }} · 原币
                  {{ maskMoney(r.flow ?? r.total_assets ?? "—") }}
                  {{ r.currency }}</template
                >
                <template
                  v-else-if="r.flow !== null && r.total_assets !== null"
                >
                  流水后总资产
                  {{ maskMoney(wholeMoney(r.total_assets)) }}
                </template>
                <template v-else-if="r.channel_assets?.length">
                  {{ r.channel_assets.length }} 个渠道 · {{ account.currency }}
                </template>
                <template v-else>{{ account.currency }}</template>
              </span>
              <span
                v-if="
                  r.reporting &&
                  r.flow !== null &&
                  r.reporting.total_assets != null
                "
                class="m-record-secondary"
                >流水后总资产
                {{ maskMoney(wholeMoney(r.reporting.total_assets)) }}
                {{ account.currency }}</span
              >
            </span>
          </span>
          <span v-if="r.channel_assets?.length" class="m-record-channels">
            <span
              v-for="ch in r.channel_assets"
              :key="ch.name"
              class="m-record-ch-chip"
            >
              <span>{{ ch.name || "未分渠道" }}</span>
              <b>{{ maskMoney(wholeMoney(ch.amount)) }}</b>
            </span>
          </span>
          <span v-if="r.note" class="m-record-note">{{ r.note }}</span>
        </button>
      </article>
    </div>

    <div v-else-if="!rows.loading && !rows.error" class="m-empty-card">
      <p>当前条件下暂无资金或总资产记录。</p>
    </div>

    <footer
      v-if="rows.data && !rows.error && (page > 0 || rows.data.next_cursor)"
      class="m-pager"
    >
      <button
        type="button"
        class="m-pager-btn"
        :disabled="locked || rows.loading || page === 0"
        @click="load(cursors[page - 1]!, page - 1, true)"
      >
        上一页
      </button>
      <span class="m-pager-info" aria-live="polite">
        <template v-if="totalPages !== null"
          >{{ page + 1 }} / {{ Math.max(totalPages, 1) }} 页 · 共
          {{ rows.data.total_count }} 条</template
        >
        <template v-else>第 {{ page + 1 }} 页</template>
      </span>
      <button
        type="button"
        class="m-pager-btn"
        :disabled="
          locked || rows.loading || !!rows.error || !rows.data?.next_cursor
        "
        @click="next"
      >
        下一页
      </button>
    </footer>
  </section>
  <details
    v-else
    ref="table"
    :open="expanded"
    class="lp-records"
    aria-labelledby="records-title"
    data-test="account-records"
    @toggle="toggle"
  >
    <summary class="lp-record-summary">
      <LedgerDisclosure :open="expanded" />
      <h2 id="records-title">账户记录</h2>
      <span
        v-if="rows.loading && rows.data"
        class="lp-spinner lp-record-spinner"
        role="status"
        aria-label="正在读取账户记录"
      />
      <button
        type="button"
        class="lp-record-add"
        data-test="records-add"
        :disabled="locked"
        @click.prevent.stop="emit('create')"
      >
        ＋ 新增记录
      </button>
    </summary>
    <div class="lp-record-filterbar">
      <form class="lp-record-filters" @submit.prevent="filter">
        <fieldset :disabled="locked">
          <label>记录开始日期<LedgerDate v-model="from" /></label>
          <label>记录结束日期<LedgerDate v-model="to" /></label>
          <label class="lp-check"
            ><input v-model="showVoided" type="checkbox" />显示已作废</label
          >
          <button type="submit">应用筛选</button>
          <button type="button" @click="reset">清除</button>
        </fieldset>
        <p v-if="filterError" class="lp-error" role="alert">
          {{ filterError }}
        </p>
      </form>
    </div>
    <p
      v-if="applied.from || applied.to || applied.status === 'all'"
      class="lp-filter-summary"
    >
      记录筛选：{{ applied.from || "不限开始" }} 至 {{ applied.to || "不限结束"
      }}{{ applied.status === "all" ? "，含已作废" : "" }}
      <button class="lp-text-button" :disabled="locked" @click="reset">
        清除
      </button>
    </p>
    <p v-if="notice" class="lp-filter-summary" role="status">{{ notice }}</p>
    <p v-if="rows.loading && !rows.data" class="lp-empty" role="status">
      正在读取账户记录…
    </p>
    <p v-if="rows.error" class="lp-error" role="alert">
      {{ errorText(rows.error) }}
    </p>
    <table v-if="rows.data?.items.length" class="lp-record-table">
      <thead>
        <tr>
          <th scope="col">日期</th>
          <th scope="col">类型</th>
          <th scope="col">转入</th>
          <th scope="col">转出</th>
          <th scope="col">
            总资产 <small>{{ account.currency }}</small>
          </th>
          <th scope="col">备注</th>
          <th scope="col">操作</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="r in rows.data.items"
          :key="r.id"
          :data-record-id="r.id"
          tabindex="-1"
          :class="{
            'lp-highlighted': highlighted === r.id,
            'lp-voided': r.voided,
          }"
        >
          <td class="lp-record-date">
            {{ r.date }}<small v-if="r.voided">已作废</small>
          </td>
          <td class="lp-record-kind">
            <span
              class="lp-kind"
              :class="
                r.flow !== null
                  ? r.flow.startsWith('-')
                    ? 'lp-out'
                    : 'lp-in'
                  : ''
              "
              >{{ recordKind(r) }}</span
            >
            <small v-if="r.flow_channel">{{ r.flow_channel }}</small>
          </td>
          <td data-label="转入" class="lp-money lp-in">
            {{
              r.flow !== null && !r.flow.startsWith("-")
                ? money(r.reporting?.flow ?? r.flow)
                : "—"
            }}
          </td>
          <td data-label="转出" class="lp-money lp-out">
            {{
              r.flow?.startsWith("-")
                ? money((r.reporting?.flow ?? r.flow).replace(/^-/, ""))
                : "—"
            }}
          </td>
          <td data-label="总资产" class="lp-money lp-record-assets">
            {{ money(r.reporting?.total_assets ?? r.total_assets) }}
            <small v-if="r.channel_assets?.length"
              >{{ r.channel_assets.length }} 个渠道</small
            >
          </td>
          <td class="lp-record-note">{{ r.note || "—" }}</td>
          <td class="lp-row-actions">
            <button
              v-if="!r.voided"
              class="lp-text-button"
              :disabled="locked"
              @click="emit('edit', r.id)"
            >
              编辑
            </button>
            <button
              class="lp-text-button"
              :disabled="locked"
              @click="emit('detail', r.id)"
            >
              详情
            </button>
          </td>
        </tr>
      </tbody>
    </table>
    <div v-else-if="!rows.loading && !rows.error" class="lp-empty">
      <h3>没有符合条件的记录</h3>
      <p>
        点“＋
        新增记录”或上方的“记一笔”开始，也可以调整记录日期、显示已作废记录。
      </p>
    </div>
    <footer v-if="rows.data && !rows.error" class="lp-table-footer">
      <div class="lp-pagination">
        <button
          :disabled="locked || rows.loading || page === 0"
          @click="load(cursors[page - 1]!, page - 1, true)"
        >
          上一页
        </button>
        <span class="lp-page-info" aria-live="polite">
          <template v-if="totalPages !== null"
            >共 {{ rows.data.total_count }} 条 ·
            <template v-if="totalPages > 0"
              >第 {{ page + 1 }} / {{ totalPages }} 页</template
            ><template v-else>0 页</template></template
          >
          <template v-else>第 {{ page + 1 }} 页 · 总数暂不可用</template>
        </span>
        <button
          :disabled="
            locked || rows.loading || !!rows.error || !rows.data?.next_cursor
          "
          @click="next"
        >
          下一页
        </button>
      </div>
    </footer>
  </details>
</template>
