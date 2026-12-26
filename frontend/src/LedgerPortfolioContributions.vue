<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { money, signedWholeMoney, wholeMoney } from "./ledgerView";
import {
  returnPercent,
  returnReasons,
  type ReturnMetric,
} from "./ledgerReturns";
import type { PortfolioBasis } from "./ledgerPortfolios";
import {
  buildPortfolioPieModel,
  portfolioMemberColor,
  type PortfolioPieMode,
} from "./portfolioContributionChart";
import LedgerPortfolioPieChart from "./LedgerPortfolioPieChart.vue";
import { appMode } from "./appMode";
import { maskMoney } from "./appPrivacy";
import { signedMetricPercent } from "./mobileFormat";

const props = defineProps<{
  basis: PortfolioBasis;
  view: "personal" | "manager";
}>();
const emit = defineEmits<{ account: [id: string] }>();

const expanded = ref<string[]>([]);
const pieMode = ref<PortfolioPieMode>("assets");
const selectedMemberId = ref("");
const archivedOpen = ref(false);

const pieModel = computed(() =>
  buildPortfolioPieModel(props.basis, pieMode.value),
);

function exactCents(value: string | null | undefined): bigint | null {
  if (value == null || !/^-?\d+(\.\d+)?$/.test(value)) return null;
  const neg = value.startsWith("-");
  const unsigned = neg ? value.slice(1) : value;
  const [whole = "0", frac = ""] = unsigned.split(".");
  const total =
    BigInt(whole || "0") * 100n + BigInt(frac.padEnd(2, "0").slice(0, 2));
  return neg ? -total : total;
}

function centsToDecimal(value: bigint): string {
  const neg = value < 0n;
  const abs = neg ? -value : value;
  return `${neg ? "-" : ""}${abs / 100n}.${String(abs % 100n).padStart(2, "0")}`;
}

const colorByAccountId = computed(
  () =>
    new Map(
      props.basis.members.map((m, index) => [
        m.account_id,
        portfolioMemberColor(index),
      ]),
    ),
);

function memberColor(accountId: string): string {
  return colorByAccountId.value.get(accountId) ?? portfolioMemberColor(0);
}

function compareByContribution(
  a: PortfolioBasis["members"][number],
  b: PortfolioBasis["members"][number],
): number {
  const assetsA = exactCents(a.assets) ?? 0n;
  const assetsB = exactCents(b.assets) ?? 0n;
  const profitA = exactCents(a.profit.value);
  const profitB = exactCents(b.profit.value);
  if (pieMode.value === "profit") {
    if (profitA === null && profitB !== null) return 1;
    if (profitA !== null && profitB === null) return -1;
    if (profitA !== null && profitB !== null && profitA !== profitB) {
      return profitA > profitB ? -1 : 1;
    }
    if (assetsA !== assetsB) return assetsA > assetsB ? -1 : 1;
    return 0;
  }
  if (assetsA !== assetsB) return assetsA > assetsB ? -1 : 1;
  if (profitA !== null && profitB !== null && profitA !== profitB) {
    return profitA > profitB ? -1 : 1;
  }
  return 0;
}

const activeMembers = computed(() =>
  props.basis.members.filter((m) => !m.archived).sort(compareByContribution),
);

const archivedMembers = computed(() =>
  props.basis.members
    .filter((m) => Boolean(m.archived))
    .sort(compareByContribution),
);

const showArchivedExpanded = computed(
  () => archivedOpen.value || activeMembers.value.length === 0,
);

const archivedSummary = computed(() => {
  let assetsSum = 0n;
  let profitSum = 0n;
  let hasProfit = false;
  for (const m of archivedMembers.value) {
    assetsSum += exactCents(m.assets) ?? 0n;
    const p = exactCents(m.profit.value);
    if (p !== null) {
      profitSum += p;
      hasProfit = true;
    }
  }
  return {
    assets: centsToDecimal(assetsSum),
    hasAssets: assetsSum > 0n,
    profit: hasProfit ? centsToDecimal(profitSum) : null,
  };
});

watch(
  () => props.basis.portfolio.id,
  () => {
    archivedOpen.value = false;
  },
);

watch(
  () => [props.basis.portfolio.id, pieMode.value],
  () => {
    selectedMemberId.value = "";
  },
);

function toggleSelect(id: string) {
  const next = selectedMemberId.value === id ? "" : id;
  selectedMemberId.value = next;
  if (next && archivedMembers.value.some((m) => m.account_id === next)) {
    archivedOpen.value = true;
  }
}

function shareDisplay(accountId: string) {
  return (
    pieModel.value.shareByAccount.get(accountId) ?? {
      label: "—",
      width: "0%",
    }
  );
}

function toggle(id: string) {
  expanded.value = expanded.value.includes(id)
    ? expanded.value.filter((value) => value !== id)
    : [...expanded.value, id];
}
const percent = (m: ReturnMetric) =>
  m.value === null ? "—" : returnPercent(m.value, m.percentage);
const reason = (m: ReturnMetric) =>
  m.value === null ? returnReasons[m.reason] : "";
</script>

<template>
  <section
    v-if="appMode"
    class="m-glass-panel m-contrib-panel"
    data-test="portfolio-contributions"
    aria-label="成员账户贡献"
  >
    <div class="m-panel-header m-contrib-header">
      <div class="m-contrib-header-left">
        <h3>成员贡献</h3>
        <span
          >{{ basis.members.length }} 个账户 · 按{{
            pieMode === "assets" ? "资产占比" : "收益贡献"
          }}排序</span
        >
      </div>
      <div class="m-mode-pills" role="group" aria-label="贡献占比维度">
        <button
          type="button"
          class="m-mode-pill"
          :aria-pressed="pieMode === 'assets'"
          @click="pieMode = 'assets'"
        >
          资产占比
        </button>
        <button
          type="button"
          class="m-mode-pill"
          :aria-pressed="pieMode === 'profit'"
          @click="pieMode = 'profit'"
        >
          收益贡献
        </button>
      </div>
    </div>

    <LedgerPortfolioPieChart
      :basis="basis"
      :mode="pieMode"
      :selected-id="selectedMemberId"
      @select="toggleSelect"
      @switch-mode="pieMode = $event"
    />

    <div v-if="activeMembers.length" class="m-contrib-list">
      <article
        v-for="m in activeMembers"
        :key="m.account_id"
        class="m-contrib-item"
        :class="{ 'is-selected': selectedMemberId === m.account_id }"
      >
        <div class="m-contrib-main">
          <div
            class="m-contrib-tap"
            role="button"
            tabindex="0"
            :aria-pressed="selectedMemberId === m.account_id"
            @click="toggleSelect(m.account_id)"
            @keydown.enter.prevent="toggleSelect(m.account_id)"
            @keydown.space.prevent="toggleSelect(m.account_id)"
          >
            <div class="m-contrib-top">
              <div class="m-contrib-name-wrap">
                <i
                  class="m-ch-dot"
                  :style="{ background: memberColor(m.account_id) }"
                  aria-hidden="true"
                />
                <strong class="m-contrib-name">{{ m.name }}</strong>
                <span class="m-market-tag">{{ m.currency }}</span>
              </div>
              <span class="m-holding-val-wrap">
                <strong class="m-contrib-assets">{{
                  maskMoney(
                    wholeMoney(
                      m.currency !== basis.currency && m.native_assets != null
                        ? m.native_assets
                        : m.assets,
                    ),
                  )
                }}</strong>
                <small v-if="m.currency !== basis.currency" class="m-val-ccy">{{
                  m.native_assets != null ? m.currency : basis.currency
                }}</small>
              </span>
            </div>
            <div class="m-contrib-mid">
              <div class="m-contrib-share-wrap">
                <div class="m-contrib-track" aria-hidden="true">
                  <i
                    class="m-contrib-fill"
                    :style="{
                      width: shareDisplay(m.account_id).width,
                      background: memberColor(m.account_id),
                    }"
                  />
                </div>
                <span
                  class="m-contrib-share"
                  :class="{
                    'stock-loss': shareDisplay(m.account_id).negative,
                  }"
                  >{{ shareDisplay(m.account_id).label }}</span
                >
              </div>
              <div class="m-contrib-pnl-wrap">
                <span
                  class="m-contrib-profit"
                  :class="
                    m.profit.value === null
                      ? ''
                      : m.profit.value.startsWith('-')
                        ? 'stock-loss'
                        : 'stock-gain'
                  "
                  >{{
                    m.profit.value === null
                      ? "—"
                      : maskMoney(signedWholeMoney(m.profit.value))
                  }}<small
                    v-if="
                      m.currency !== basis.currency && m.profit.value !== null
                    "
                    class="m-val-ccy"
                  >
                    {{ basis.currency }}</small
                  ></span
                >
                <em
                  class="m-contrib-rate"
                  :class="
                    (view === 'personal' ? m.modified_dietz : m.twr).value ===
                    null
                      ? ''
                      : (view === 'personal'
                            ? m.modified_dietz
                            : m.twr
                          ).value?.startsWith('-')
                        ? 'stock-loss'
                        : 'stock-gain'
                  "
                  >{{
                    signedMetricPercent(
                      view === "personal" ? m.modified_dietz : m.twr,
                    )
                  }}</em
                >
              </div>
            </div>
            <div
              v-if="m.currency !== basis.currency"
              class="m-holding-fx-bar m-contrib-fx-bar"
            >
              <span>{{ m.currency }} 计价</span>
              <span
                >折合 ≈ {{ maskMoney(wholeMoney(m.assets)) }}
                {{ basis.currency }}</span
              >
            </div>
          </div>
          <div class="m-contrib-foot">
            <button
              type="button"
              class="m-contrib-toggle"
              :aria-expanded="expanded.includes(m.account_id)"
              @click="toggle(m.account_id)"
            >
              {{
                expanded.includes(m.account_id) ? "收起明细 ▴" : "查看明细 ▾"
              }}
            </button>
            <button
              type="button"
              class="m-contrib-enter"
              :aria-label="`查看${m.name}`"
              @click="emit('account', m.account_id)"
            >
              进入持仓 ›
            </button>
          </div>
        </div>
        <div v-if="expanded.includes(m.account_id)" class="m-contrib-detail">
          <div>
            <span>年化收益率</span>
            <strong>{{
              signedMetricPercent(
                view === "personal" ? m.xirr : m.twr_annualized,
              )
            }}</strong>
          </div>
          <div>
            <span>统计区间</span>
            <strong>{{
              m.from && m.to ? `${m.from} ~ ${m.to}` : "尚未开始"
            }}</strong>
          </div>
          <div>
            <span>最近资产日</span>
            <strong>{{ m.source_date || "按转入推算" }}</strong>
          </div>
        </div>
      </article>
    </div>

    <div
      v-if="archivedMembers.length"
      class="m-contrib-archived-group"
      data-test="contrib-archived-group"
    >
      <button
        v-if="activeMembers.length"
        type="button"
        class="m-contrib-archived-toggle"
        :aria-expanded="showArchivedExpanded"
        data-test="contrib-archived-toggle"
        @click="archivedOpen = !archivedOpen"
      >
        <span class="m-contrib-arch-left">
          <svg
            viewBox="0 0 18 18"
            width="14"
            height="14"
            fill="none"
            aria-hidden="true"
          >
            <rect
              x="2.2"
              y="3"
              width="13.6"
              height="3.2"
              rx="1"
              stroke="currentColor"
              stroke-width="1.4"
            />
            <path
              d="M3.5 6.2v7.6a1.2 1.2 0 001.2 1.2h8.6a1.2 1.2 0 001.2-1.2V6.2M7.2 9.6h3.6"
              stroke="currentColor"
              stroke-width="1.4"
              stroke-linecap="round"
            />
          </svg>
          <strong>已归档历史账户</strong>
          <span class="m-contrib-arch-cnt"
            >{{ archivedMembers.length }} 个</span
          >
        </span>
        <span class="m-contrib-arch-right">
          <span v-if="archivedSummary.hasAssets" class="m-contrib-arch-assets">
            资产 {{ maskMoney(wholeMoney(archivedSummary.assets)) }}
          </span>
          <span
            v-if="archivedSummary.profit !== null"
            class="m-contrib-arch-pnl"
            :class="
              archivedSummary.profit.startsWith('-')
                ? 'stock-loss'
                : /[1-9]/.test(archivedSummary.profit)
                  ? 'stock-gain'
                  : ''
            "
          >
            历史收益 {{ maskMoney(signedWholeMoney(archivedSummary.profit)) }}
          </span>
          <span class="m-contrib-arch-caret">{{
            showArchivedExpanded ? "收起 ▴" : "展开 ▾"
          }}</span>
        </span>
      </button>

      <div v-if="showArchivedExpanded" class="m-contrib-archived-list">
        <article
          v-for="m in archivedMembers"
          :key="m.account_id"
          class="m-contrib-item is-archived"
          :class="{ 'is-selected': selectedMemberId === m.account_id }"
        >
          <div class="m-contrib-main">
            <div
              class="m-contrib-tap"
              role="button"
              tabindex="0"
              :aria-pressed="selectedMemberId === m.account_id"
              @click="toggleSelect(m.account_id)"
              @keydown.enter.prevent="toggleSelect(m.account_id)"
              @keydown.space.prevent="toggleSelect(m.account_id)"
            >
              <div class="m-contrib-top">
                <div class="m-contrib-name-wrap">
                  <i
                    class="m-ch-dot"
                    :style="{ background: memberColor(m.account_id) }"
                    aria-hidden="true"
                  />
                  <strong class="m-contrib-name">{{ m.name }}</strong>
                  <span class="m-archived-chip">已归档</span>
                  <span class="m-market-tag">{{ m.currency }}</span>
                </div>
                <span class="m-holding-val-wrap">
                  <strong class="m-contrib-assets">{{
                    maskMoney(
                      wholeMoney(
                        m.currency !== basis.currency && m.native_assets != null
                          ? m.native_assets
                          : m.assets,
                      ),
                    )
                  }}</strong>
                  <small
                    v-if="m.currency !== basis.currency"
                    class="m-val-ccy"
                    >{{
                      m.native_assets != null ? m.currency : basis.currency
                    }}</small
                  >
                </span>
              </div>
              <div class="m-contrib-mid">
                <div class="m-contrib-share-wrap">
                  <div class="m-contrib-track" aria-hidden="true">
                    <i
                      class="m-contrib-fill"
                      :style="{
                        width: shareDisplay(m.account_id).width,
                        background: memberColor(m.account_id),
                      }"
                    />
                  </div>
                  <span
                    class="m-contrib-share"
                    :class="{
                      'stock-loss': shareDisplay(m.account_id).negative,
                    }"
                    >{{ shareDisplay(m.account_id).label }}</span
                  >
                </div>
                <div class="m-contrib-pnl-wrap">
                  <span
                    class="m-contrib-profit"
                    :class="
                      m.profit.value === null
                        ? ''
                        : m.profit.value.startsWith('-')
                          ? 'stock-loss'
                          : 'stock-gain'
                    "
                    >{{
                      m.profit.value === null
                        ? "—"
                        : maskMoney(signedWholeMoney(m.profit.value))
                    }}<small
                      v-if="
                        m.currency !== basis.currency && m.profit.value !== null
                      "
                      class="m-val-ccy"
                    >
                      {{ basis.currency }}</small
                    ></span
                  >
                  <em
                    class="m-contrib-rate"
                    :class="
                      (view === 'personal' ? m.modified_dietz : m.twr).value ===
                      null
                        ? ''
                        : (view === 'personal'
                              ? m.modified_dietz
                              : m.twr
                            ).value?.startsWith('-')
                          ? 'stock-loss'
                          : 'stock-gain'
                    "
                    >{{
                      signedMetricPercent(
                        view === "personal" ? m.modified_dietz : m.twr,
                      )
                    }}</em
                  >
                </div>
              </div>
              <div
                v-if="m.currency !== basis.currency"
                class="m-holding-fx-bar m-contrib-fx-bar"
              >
                <span>{{ m.currency }} 计价</span>
                <span
                  >折合 ≈ {{ maskMoney(wholeMoney(m.assets)) }}
                  {{ basis.currency }}</span
                >
              </div>
            </div>
            <div class="m-contrib-foot">
              <button
                type="button"
                class="m-contrib-toggle"
                :aria-expanded="expanded.includes(m.account_id)"
                @click="toggle(m.account_id)"
              >
                {{
                  expanded.includes(m.account_id) ? "收起明细 ▴" : "查看明细 ▾"
                }}
              </button>
              <button
                type="button"
                class="m-contrib-enter"
                :aria-label="`查看${m.name}`"
                @click="emit('account', m.account_id)"
              >
                查看历史 ›
              </button>
            </div>
          </div>
          <div v-if="expanded.includes(m.account_id)" class="m-contrib-detail">
            <div>
              <span>年化收益率</span>
              <strong>{{
                signedMetricPercent(
                  view === "personal" ? m.xirr : m.twr_annualized,
                )
              }}</strong>
            </div>
            <div>
              <span>统计区间</span>
              <strong>{{
                m.from && m.to ? `${m.from} ~ ${m.to}` : "尚未开始"
              }}</strong>
            </div>
            <div>
              <span>最近资产日</span>
              <strong>{{ m.source_date || "按转入推算" }}</strong>
            </div>
          </div>
        </article>
      </div>
    </div>
    <footer class="m-contrib-total">
      <span>组合合计</span>
      <div class="m-contrib-total-right">
        <strong>{{ maskMoney(wholeMoney(basis.closing?.assets)) }}</strong>
        <span
          :class="
            basis.returns.profit.value === null
              ? ''
              : basis.returns.profit.value.startsWith('-')
                ? 'stock-loss'
                : 'stock-gain'
          "
        >
          收益
          {{
            basis.returns.profit.value === null
              ? "—"
              : maskMoney(signedWholeMoney(basis.returns.profit.value))
          }}
        </span>
      </div>
    </footer>
  </section>
  <div v-else class="lp-contributions" data-test="portfolio-contributions">
    <div class="lp-contrib-pie-card">
      <div class="lp-contrib-pie-head">
        <div>
          <strong>成员贡献分布</strong>
          <p class="lp-muted">
            各成员按所选区间计算；较晚开始记录或已归档的账户，均完整计入历史收益。
          </p>
        </div>
        <div class="lp-segment" role="group" aria-label="贡献占比维度">
          <button
            type="button"
            :aria-pressed="pieMode === 'assets'"
            @click="pieMode = 'assets'"
          >
            资产占比
          </button>
          <button
            type="button"
            :aria-pressed="pieMode === 'profit'"
            @click="pieMode = 'profit'"
          >
            收益贡献
          </button>
        </div>
      </div>
      <LedgerPortfolioPieChart
        :basis="basis"
        :mode="pieMode"
        :selected-id="selectedMemberId"
        @select="toggleSelect"
        @switch-mode="pieMode = $event"
      />
    </div>
    <table class="lp-contribution-table">
      <thead>
        <tr>
          <th>账户</th>
          <th>期末资产</th>
          <th class="lp-contribution-extra">资产占比</th>
          <th>区间收益</th>
          <th class="lp-contribution-extra">自身收益率</th>
          <th><span class="lp-visually-hidden">操作</span></th>
        </tr>
      </thead>
      <tbody>
        <template v-for="(m, index) in basis.members" :key="m.account_id">
          <tr
            :class="{
              'lp-contribution-selected': selectedMemberId === m.account_id,
            }"
            @click="toggleSelect(m.account_id)"
          >
            <th scope="row">
              <button
                class="lp-text-button lp-contribution-name"
                :aria-expanded="expanded.includes(m.account_id)"
                @click.stop="toggle(m.account_id)"
              >
                <i
                  class="lp-contrib-dot"
                  :style="{ background: portfolioMemberColor(index) }"
                  aria-hidden="true"
                />
                {{ m.name }}
                <span v-if="m.archived" class="lp-archived-badge">已归档</span>
                <span aria-hidden="true">{{
                  expanded.includes(m.account_id) ? "−" : "＋"
                }}</span></button
              ><small
                >{{ m.currency }} ·
                {{
                  m.first_date ? `${m.first_date} 起计入` : "此区间尚无记录"
                }}</small
              >
            </th>
            <td>{{ money(m.assets) }}</td>
            <td class="lp-contribution-extra">{{ percent(m.asset_share) }}</td>
            <td :class="{ 'lp-negative': m.profit.value?.startsWith('-') }">
              {{ money(m.profit.value) }}
            </td>
            <td
              class="lp-contribution-extra"
              :title="reason(view === 'personal' ? m.modified_dietz : m.twr)"
            >
              {{ percent(view === "personal" ? m.modified_dietz : m.twr) }}
            </td>
            <td>
              <button
                class="lp-text-button"
                :aria-label="`查看${m.name}`"
                @click.stop="emit('account', m.account_id)"
              >
                查看
              </button>
            </td>
          </tr>
          <tr
            v-if="expanded.includes(m.account_id)"
            class="lp-contribution-detail"
          >
            <td colspan="6">
              <dl>
                <div>
                  <dt>资产占比</dt>
                  <dd>{{ percent(m.asset_share) }}</dd>
                </div>
                <div>
                  <dt>
                    {{
                      view === "personal" ? "资金加权收益率" : "时间加权收益率"
                    }}
                  </dt>
                  <dd>
                    {{
                      percent(view === "personal" ? m.modified_dietz : m.twr)
                    }}
                  </dd>
                </div>
                <div>
                  <dt>年化收益率</dt>
                  <dd>
                    {{
                      percent(view === "personal" ? m.xirr : m.twr_annualized)
                    }}
                  </dd>
                </div>
                <div>
                  <dt>实际统计区间</dt>
                  <dd>
                    {{ m.from && m.to ? `${m.from} 至 ${m.to}` : "尚未开始" }}
                  </dd>
                </div>
                <div>
                  <dt>最近明确资产日期</dt>
                  <dd>
                    {{ m.source_date || "按转入记录推算"
                    }}{{ m.carried ? "，其后计入净转入" : "" }}
                  </dd>
                </div>
              </dl>
            </td>
          </tr>
        </template>
      </tbody>
      <tfoot>
        <tr>
          <th>组合合计</th>
          <td>{{ money(basis.closing?.assets) }}</td>
          <td class="lp-contribution-extra">
            {{
              basis.closing?.assets && /[1-9]/.test(basis.closing.assets)
                ? "100.00%"
                : "—"
            }}
          </td>
          <td>{{ money(basis.returns.profit.value) }}</td>
          <td class="lp-contribution-extra">—</td>
          <td />
        </tr>
      </tfoot>
    </table>
    <p class="lp-field-hint">
      金额单位
      {{ basis.currency }}。成员收益金额与组合收益核对；成员自身收益率分别计算。
    </p>
  </div>
</template>
