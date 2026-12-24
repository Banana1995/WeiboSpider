<script setup lang="ts">
import { computed, ref, watch } from "vue";
import LedgerDialog from "./LedgerDialog.vue";
import type { Account, AccountListSummary } from "./ledger";
import type { Portfolio } from "./ledgerPortfolios";
import { maskMoney } from "./appPrivacy";
import { signedWholeMoney, wholeMoney } from "./ledgerView";
import { signedRateText } from "./mobileFormat";
import {
  buildSwitcherSections,
  filterArchivedAccounts,
  type MobileAppScope,
  type SwitcherGroupMode,
} from "./mobileAccountPrefs";

const props = defineProps<{
  accounts: Account[];
  summaries: Record<string, AccountListSummary>;
  portfolios: Portfolio[];
  activeScope: MobileAppScope;
  selectedAccountId: string;
  selectedPortfolioId: string;
  pinnedIds: string[];
  groupMode: SwitcherGroupMode;
}>();

const emit = defineEmits<{
  close: [];
  selectAccount: [id: string];
  selectArchived: [id: string];
  selectPortfolio: [id: string];
  togglePin: [id: string];
  changeMode: [mode: SwitcherGroupMode];
}>();

const search = ref("");
const archivedExpanded = ref(false);

const activeAccounts = computed(() =>
  props.accounts.filter((a) => !a.archived),
);
const allArchived = computed(() =>
  props.accounts.filter((a) => Boolean(a.archived)),
);
const filteredArchived = computed(() =>
  filterArchivedAccounts(props.accounts, search.value),
);
const matchingPortfolios = computed(() => {
  const q = search.value.trim().toLowerCase();
  if (!q) return props.portfolios;
  return props.portfolios.filter(
    (p) =>
      p.name.toLowerCase().includes(q) || p.currency.toLowerCase().includes(q),
  );
});
const showSearch = computed(
  () => activeAccounts.value.length > 6 || search.value.trim().length > 0,
);
const sections = computed(() =>
  buildSwitcherSections({
    accounts: props.accounts,
    summaries: props.summaries,
    portfolios: props.portfolios,
    pinnedIds: props.pinnedIds,
    mode: props.groupMode,
    query: search.value,
  }),
);
const archivedOpen = computed(
  () =>
    archivedExpanded.value ||
    (search.value.trim().length > 0 && filteredArchived.value.length > 0),
);
const captionText = computed(() => {
  const parts: string[] = [];
  if (props.portfolios.length) parts.push(`${props.portfolios.length} 个组合`);
  parts.push(`${activeAccounts.value.length} 个活跃`);
  if (allArchived.value.length)
    parts.push(`${allArchived.value.length} 个已归档`);
  return parts.join(" · ");
});

watch(search, (value) => {
  if (!value.trim()) archivedExpanded.value = false;
});

function formatShortDate(date: string | null | undefined): string {
  if (!date) return "";
  return date.length >= 10 ? date.slice(5, 10) : date;
}

function accountSubtitle(account: Account): string {
  const summary = props.summaries[account.id];
  if (!summary) return `始于 ${account.opening_date}`;
  const kind = summary.has_stock_book ? "持仓账本" : "资产快照";
  if (summary.latest_asset_date) {
    return `${kind} · 净值日 ${formatShortDate(summary.latest_asset_date)}`;
  }
  return summary.row_count > 0
    ? `${kind} · ${summary.row_count} 条记录`
    : `始于 ${account.opening_date}`;
}

function formatRate(rate: string | null | undefined): string {
  if (rate == null) return "";
  return signedRateText(rate);
}

function profitClass(value: string | null | undefined): string {
  if (value == null) return "";
  if (value.startsWith("-")) return "stock-loss";
  return /[1-9]/.test(value) ? "stock-gain" : "";
}

function isPinned(id: string): boolean {
  return props.pinnedIds.includes(id);
}

const modeOptions: readonly { key: SwitcherGroupMode; label: string }[] = [
  { key: "group", label: "按归属" },
  { key: "assets", label: "按资产降序" },
  { key: "currency", label: "按币种" },
];
</script>

<template>
  <LedgerDialog
    title="切换视角与账户"
    :caption="captionText"
    :show-write-status="false"
    @close="emit('close')"
  >
    <div
      class="lp-dialog-body m-sheet-body m-switcher-body"
      data-test="mobile-account-switcher"
    >
      <div class="m-switcher-toolbar">
        <label v-if="showSearch" class="m-switcher-search">
          <span class="sr-only">搜索账户</span>
          <input
            v-model="search"
            type="search"
            placeholder="搜索账户名或币种…"
            autocomplete="off"
            data-test="switcher-search"
          />
        </label>
        <div
          v-if="activeAccounts.length > 1"
          class="m-switcher-modes"
          role="group"
          aria-label="账户分组方式"
        >
          <button
            v-for="item in modeOptions"
            :key="item.key"
            type="button"
            class="m-switcher-mode-pill"
            :aria-pressed="groupMode === item.key"
            :data-test="`switcher-mode-${item.key}`"
            @click="emit('changeMode', item.key)"
          >
            {{ item.label }}
          </button>
        </div>
      </div>

      <section
        v-if="matchingPortfolios.length"
        class="m-switcher-group"
        aria-label="账户组合"
      >
        <div class="m-switcher-group-head">
          <span>聚合组合视角</span>
        </div>
        <div class="m-switcher-list">
          <button
            v-for="p in matchingPortfolios"
            :key="p.id"
            type="button"
            class="m-switcher-portfolio-row"
            :class="{
              'is-selected':
                activeScope === 'portfolios' && selectedPortfolioId === p.id,
            }"
            :data-test="`switcher-portfolio-${p.id}`"
            @click="emit('selectPortfolio', p.id)"
          >
            <span class="m-switcher-row-left">
              <span class="m-switcher-title-line">
                <strong>{{ p.name }}</strong>
                <span class="m-ccy-pill">{{ p.currency }}</span>
              </span>
              <small>{{ p.account_ids.length }} 个成员合并视角</small>
            </span>
            <span class="m-switcher-row-right">
              <span
                v-if="
                  activeScope === 'portfolios' && selectedPortfolioId === p.id
                "
                class="m-switcher-check"
                aria-label="当前选中"
                >✓</span
              >
              <span v-else class="m-row-chevron" aria-hidden="true">›</span>
            </span>
          </button>
        </div>
      </section>

      <section
        v-for="sec in sections"
        :key="sec.id"
        class="m-switcher-group"
        :aria-label="sec.title"
        :data-test="`switcher-section-${sec.kind}`"
      >
        <div class="m-switcher-group-head">
          <span :class="{ 'is-pinned-head': sec.kind === 'pinned' }">
            {{ sec.kind === "pinned" ? `★ ${sec.title}` : sec.title }}
            <em>({{ sec.accounts.length }})</em>
          </span>
          <small v-if="sec.kind === 'pinned'">点星标调整</small>
        </div>
        <div class="m-switcher-list">
          <div
            v-for="a in sec.accounts"
            :key="a.id"
            class="m-switcher-account-item"
            :class="{
              'is-selected':
                activeScope === 'account' && selectedAccountId === a.id,
            }"
          >
            <button
              type="button"
              class="m-switcher-star"
              :class="{ 'is-pinned': isPinned(a.id) }"
              :aria-pressed="isPinned(a.id)"
              :aria-label="
                isPinned(a.id) ? `取消置顶${a.name}` : `置顶${a.name}`
              "
              :data-test="`switcher-pin-${a.id}`"
              @click.stop="emit('togglePin', a.id)"
            >
              {{ isPinned(a.id) ? "★" : "☆" }}
            </button>
            <button
              type="button"
              class="m-switcher-account-btn"
              :data-test="`switcher-account-${a.id}`"
              @click="emit('selectAccount', a.id)"
            >
              <span class="m-switcher-row-left">
                <span class="m-switcher-title-line">
                  <strong>{{ a.name }}</strong>
                  <span class="m-ccy-pill">{{ a.currency }}</span>
                  <span
                    v-if="
                      activeScope === 'account' && selectedAccountId === a.id
                    "
                    class="m-switcher-check"
                    aria-label="当前选中"
                    >✓</span
                  >
                </span>
                <small>{{ accountSubtitle(a) }}</small>
              </span>
              <span class="m-switcher-row-right">
                <strong class="m-switcher-assets">{{
                  summaries[a.id]?.latest_assets != null
                    ? maskMoney(wholeMoney(summaries[a.id]!.latest_assets))
                    : "—"
                }}</strong>
                <span
                  v-if="summaries[a.id]?.profit != null"
                  class="m-switcher-pnl"
                  :class="profitClass(summaries[a.id]?.profit)"
                >
                  <span>{{
                    maskMoney(signedWholeMoney(summaries[a.id]!.profit))
                  }}</span>
                  <em v-if="summaries[a.id]?.return_rate != null">{{
                    formatRate(summaries[a.id]!.return_rate)
                  }}</em>
                </span>
                <span v-else class="m-switcher-pnl is-muted">—</span>
              </span>
            </button>
          </div>
        </div>
      </section>

      <p
        v-if="
          !sections.length &&
          !matchingPortfolios.length &&
          !filteredArchived.length
        "
        class="m-empty-inline"
      >
        没有匹配的账户或组合
      </p>

      <section
        v-if="allArchived.length && (!search.trim() || filteredArchived.length)"
        class="m-switcher-archived"
        aria-label="已归档历史账户"
      >
        <button
          type="button"
          class="m-switcher-archived-toggle"
          :aria-expanded="archivedOpen"
          data-test="switcher-archived-toggle"
          @click="archivedExpanded = !archivedExpanded"
        >
          <span>已归档历史账户 ({{ filteredArchived.length }})</span>
          <span>{{ archivedOpen ? "收起 ▴" : "展开 ▾" }}</span>
        </button>
        <div v-if="archivedOpen" class="m-switcher-archived-list">
          <button
            v-for="a in filteredArchived"
            :key="a.id"
            type="button"
            class="m-switcher-archived-row"
            :data-test="`switcher-archived-${a.id}`"
            @click="emit('selectArchived', a.id)"
          >
            <span class="m-switcher-row-left">
              <span class="m-switcher-title-line">
                <strong>{{ a.name }}</strong>
                <span class="m-ccy-pill">{{ a.currency }}</span>
              </span>
              <small>
                已归档<template v-if="a.archived_at">
                  · {{ a.archived_at.slice(0, 10) }}</template
                >
              </small>
            </span>
            <span class="m-switcher-row-right">
              <strong
                v-if="summaries[a.id]?.profit != null"
                class="m-switcher-pnl"
                :class="profitClass(summaries[a.id]?.profit)"
              >
                {{ maskMoney(signedWholeMoney(summaries[a.id]!.profit)) }}
              </strong>
              <small>历史收益 ›</small>
            </span>
          </button>
        </div>
      </section>
    </div>
  </LedgerDialog>
</template>
