<script setup lang="ts">
import { ref } from "vue";
import { money } from "./ledgerView";
import {
  returnPercent,
  returnReasons,
  type ReturnMetric,
} from "./ledgerReturns";
import type { PortfolioBasis } from "./ledgerPortfolios";
import { appMode } from "./appMode";
import { maskMoney } from "./appPrivacy";
defineProps<{ basis: PortfolioBasis; view: "personal" | "manager" }>();
const emit = defineEmits<{ account: [id: string] }>();
const expanded = ref<string[]>([]);
const memberColors = [
  "#2b5ce6",
  "#12936f",
  "#d97706",
  "#7c5cff",
  "#d94452",
  "#0ea5e9",
];
const memberColor = (index: number) =>
  memberColors[index % memberColors.length]!;
function shareWidth(m: ReturnMetric): string {
  const pct =
    m.percentage !== null
      ? Number(m.percentage)
      : m.value !== null
        ? Number(m.value) * 100
        : NaN;
  if (!Number.isFinite(pct) || pct <= 0) return "0%";
  return `${Math.max(4, Math.min(100, pct))}%`;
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
    <div class="m-panel-header">
      <h3>成员贡献</h3>
      <span>{{ basis.members.length }} 个账户 · {{ basis.currency }}</span>
    </div>
    <div class="m-contrib-list">
      <article
        v-for="(m, index) in basis.members"
        :key="m.account_id"
        class="m-contrib-item"
      >
        <div class="m-contrib-main">
          <div class="m-contrib-top">
            <div class="m-contrib-name-wrap">
              <i
                class="m-ch-dot"
                :style="{ background: memberColor(index) }"
                aria-hidden="true"
              />
              <strong class="m-contrib-name">{{ m.name }}</strong>
              <span class="m-market-tag">{{ m.currency }}</span>
            </div>
            <strong class="m-contrib-assets">{{
              maskMoney(money(m.assets))
            }}</strong>
          </div>
          <div class="m-contrib-mid">
            <div class="m-contrib-share-wrap">
              <div class="m-contrib-track" aria-hidden="true">
                <i
                  class="m-contrib-fill"
                  :style="{
                    width: shareWidth(m.asset_share),
                    background: memberColor(index),
                  }"
                />
              </div>
              <span class="m-contrib-share">{{ percent(m.asset_share) }}</span>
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
                    : `${m.profit.value.startsWith("-") ? "" : "+"}${maskMoney(money(m.profit.value))}`
                }}</span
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
                  percent(view === "personal" ? m.modified_dietz : m.twr)
                }}</em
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
              percent(view === "personal" ? m.xirr : m.twr_annualized)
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
    <footer class="m-contrib-total">
      <span>组合合计</span>
      <div class="m-contrib-total-right">
        <strong>{{ maskMoney(money(basis.closing?.assets)) }}</strong>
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
              : `${basis.returns.profit.value.startsWith("-") ? "" : "+"}${maskMoney(money(basis.returns.profit.value))}`
          }}
        </span>
      </div>
    </footer>
  </section>
  <div v-else class="lp-contributions" data-test="portfolio-contributions">
    <p class="lp-muted">
      各成员按所选区间计算；较晚开始记录的账户，从其首次记录起计入。
    </p>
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
        <template v-for="m in basis.members" :key="m.account_id">
          <tr>
            <th scope="row">
              <button
                class="lp-text-button lp-contribution-name"
                :aria-expanded="expanded.includes(m.account_id)"
                @click="toggle(m.account_id)"
              >
                {{ m.name }}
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
                @click="emit('account', m.account_id)"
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
