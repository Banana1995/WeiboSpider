<script setup lang="ts">
import LedgerDate from "./LedgerDate.vue";
import { computed, ref } from "vue";
import LedgerDialog from "./LedgerDialog.vue";
import LedgerSecurityDialog from "./LedgerSecurityDialog.vue";
import {
  errorText,
  failure,
  newID,
  PendingWrite,
  request,
  type Account,
  type FXQuote,
  type Instrument,
} from "./ledger";
import { holdingNumber } from "./holdings";
import {
  cashCurrencies,
  currencyName,
  validCashBalances,
  type CashBalance,
} from "./cashBalances";
import { todayShanghai, validDay } from "./ledgerView";
import { appMode } from "./appMode";
import {
  positiveDecimal,
  stockLabels,
  tradePreview,
  validateStockBook,
  type StockBook,
  type StockEntry,
  type StockItem,
  type StockWriteResult,
} from "./stockBook";
import { useLedgerWorkspace } from "./useLedgerWorkspace";

const props = defineProps<{
  account: Account;
  book: StockBook;
  item?: StockItem;
  entry?: StockEntry;
  mode:
    | "buy"
    | "sell"
    | "dividend"
    | "tax"
    | "cash"
    | "void"
    | "opening"
    | "clear_opening";
}>();
const emit = defineEmits<{ close: []; saved: [] }>();
const { locked, busy, error, send } = useLedgerWorkspace();
const version = ref(props.book.version);
const basis = ref(props.book);
const security = ref<Instrument | undefined>(props.item?.instrument);
const channel = ref(props.entry?.channel ?? "");
const localHK = computed(
  () =>
    security.value?.market === "HK" &&
    basis.value.hk_local_channels?.includes(channel.value.trim()),
);
const settlementCurrency = computed(() =>
  localHK.value
    ? "HKD"
    : (props.entry?.fx_currency ??
      basis.value.settlement_currency ??
      props.account.currency),
);
const kind = ref(
  props.entry?.kind ??
    (props.mode === "sell"
      ? "sell"
      : props.mode === "dividend"
        ? "dividend"
        : "buy"),
);
const date = ref(props.entry?.date ?? todayShanghai());
const quantity = ref(
  props.entry?.quantity ??
    (props.mode === "opening" ? (props.item?.quantity ?? "") : ""),
);
const price = ref(props.entry?.price ?? "");
// 手机上不预填 0：未知费用不能按零记录，让用户自己确认。
const fee = ref(props.entry?.fee ?? (appMode ? "" : "0"));
const amount = ref(props.entry?.amount ?? "");
type DraftCash = CashBalance & {
  key: number;
  savedAmount?: string;
  localHK?: boolean;
};
let nextCashKey = 0;
function collectChannels(b: StockBook) {
  return [
    ...new Set(
      [
        ...b.items.flatMap((i) => i.channels.map((c) => c.channel)),
        ...b.entries.map((e) => e.channel),
        ...(b.cash_balances ?? []).map((c) => c.channel),
      ].filter((s): s is string => !!s),
    ),
  ].sort();
}
const channelNames = computed(() => collectChannels(basis.value));
function initialCashRows(): DraftCash[] {
  const existing = (
    props.book.settlement_currency ? [] : (props.book.cash_balances ?? [])
  ).map((r) => ({
    ...r,
    key: nextCashKey++,
    savedAmount: r.amount,
  }));
  if (props.mode !== "cash" || existing.length > 0) return existing;
  const known = collectChannels(props.book);
  const prefillAmount =
    !props.book.settlement_currency &&
    props.book.cash_date &&
    props.book.cash &&
    props.book.cash !== "0.00"
      ? props.book.cash
      : "";
  return [
    {
      key: nextCashKey++,
      channel: known.length === 1 ? known[0]! : "",
      currency: props.account.currency,
      amount: prefillAmount,
    },
  ];
}
const cashRows = ref<DraftCash[]>(initialCashRows());
function addCashRow() {
  const lastChannel =
    cashRows.value.at(-1)?.channel.trim() ||
    (channelNames.value.length === 1 ? channelNames.value[0]! : "");
  const used = new Set(
    lastChannel
      ? cashRows.value
          .filter((r) => r.channel.trim() === lastChannel)
          .map((r) => r.currency)
      : [],
  );
  const nextCurrency =
    cashCurrencies.find((c) => !used.has(c)) ?? props.account.currency;
  cashRows.value.push({
    key: nextCashKey++,
    channel: lastChannel,
    currency: nextCurrency,
    amount: "",
  });
}
function changedCash() {
  return cashRows.value.filter(
    (r) =>
      r.savedAmount === undefined ||
      r.savedAmount !== r.amount ||
      (r.currency === "HKD" && r.localHK),
  );
}
const amountOnly = computed(
  () => kind.value === "dividend" || kind.value === "tax",
);
const fx = ref(
  props.entry?.fx && positiveDecimal(props.entry.fx, 8)
    ? props.entry.fx
    : props.item?.instrument.currency === settlementCurrency.value
      ? "1"
      : "",
);
const note = ref(props.entry?.note ?? "");
const validation = ref("");
const fxLoading = ref(false);
const fxInfo = ref("");
const refreshing = ref(false);
const initial = JSON.stringify([
  security.value,
  kind.value,
  date.value,
  quantity.value,
  price.value,
  fee.value,
  amount.value,
  fx.value,
  note.value,
  channel.value,
  cashRows.value,
]);
const dirty = computed(
  () =>
    initial !==
    JSON.stringify([
      security.value,
      kind.value,
      date.value,
      quantity.value,
      price.value,
      fee.value,
      amount.value,
      fx.value,
      note.value,
      channel.value,
      cashRows.value,
    ]),
);
const title = computed(() =>
  props.mode === "cash"
    ? "更新现金余额"
    : props.mode === "void"
      ? "删除交易记录"
      : props.mode === "clear_opening"
        ? "移除旧持仓"
        : props.mode === "opening"
          ? "补录初始买入"
          : props.entry
            ? "修改交易记录"
            : props.mode === "buy"
              ? "买入 / 加仓"
              : props.mode === "sell"
                ? "卖出 / 减仓"
                : "记录分红",
);
const preview = computed(() =>
  tradePreview(quantity.value, price.value, fee.value, kind.value),
);
const foreign = computed(
  () => security.value && security.value.currency !== settlementCurrency.value,
);
const nativeB = computed(
  () =>
    !basis.value.settlement_currency &&
    !!basis.value.cash_balances?.length &&
    ((security.value?.market === "SZ" &&
      security.value.code.startsWith("200")) ||
      (security.value?.market === "SH" &&
        security.value.code.startsWith("900"))),
);
const requiresFX = computed(
  () =>
    !!foreign.value &&
    !nativeB.value &&
    (!!props.entry?.event ||
      (!!basis.value.cash_date &&
        props.mode !== "opening" &&
        !props.entry?.opening &&
        date.value >= basis.value.cash_date &&
        !(
          props.entry?.fx === "0.00000000" && date.value === props.entry.date
        ))),
);
error.value = "";
function selected(i: Instrument) {
  security.value =
    basis.value.items.find(
      (row) =>
        row.instrument.market === i.market && row.instrument.code === i.code,
    )?.instrument ?? i;
  fx.value = i.currency === settlementCurrency.value ? "1" : "";
}
async function loadFX() {
  if (!security.value || !foreign.value || !validDay(date.value)) return;
  fxLoading.value = true;
  validation.value = "";
  try {
    const day = props.entry?.event?.pay_date ?? date.value;
    const mode = day >= todayShanghai() ? "latest" : "historical";
    const q = await request<FXQuote>(
      `/fx?base=${security.value.currency}&quote=${settlementCurrency.value}&mode=${mode}${mode === "historical" ? `&date=${day}` : ""}`,
    );
    if (
      q.base !== security.value.currency ||
      q.quote !== settlementCurrency.value ||
      !positiveDecimal(q.rate, 8)
    )
      throw new Error("汇率响应无效");
    fxInfo.value = `${q.date} 参考汇率 ${q.rate}（${q.source}）；结算汇率以交割单为准。`;
  } catch (e) {
    validation.value = errorText(failure(e));
  } finally {
    fxLoading.value = false;
  }
}
async function reloadBasis() {
  if (locked.value || refreshing.value) return;
  refreshing.value = true;
  try {
    const b = validateStockBook(
      await request<StockBook>(`/accounts/${props.account.id}/stock-book`),
      props.account,
    );
    version.value = b.version;
    basis.value = b;
    if (props.mode === "cash" && b.cash_balances?.length) {
      const drafts = changedCash();
      cashRows.value = b.cash_balances.map((r) => {
        const draft = drafts.find(
          (d) => d.channel.trim() === r.channel && d.currency === r.currency,
        );
        return {
          ...r,
          amount: draft?.amount ?? r.amount,
          savedAmount: r.amount,
          key: nextCashKey++,
        };
      });
      cashRows.value.push(
        ...drafts.filter(
          (d) =>
            !cashRows.value.some(
              (r) =>
                r.channel === d.channel.trim() && r.currency === d.currency,
            ),
        ),
      );
    }
    error.value = "";
    if (security.value && !props.entry)
      security.value =
        b.items.find(
          (i) =>
            i.instrument.market === security.value?.market &&
            i.instrument.code === security.value?.code,
        )?.instrument ?? security.value;
    validation.value = b.cash_balances?.length
      ? "现金余额已刷新，请核对渠道、币种和填写的金额后保存。"
      : `当前现金余额 ${holdingNumber(b.cash, 2)} ${b.currency}。请核对后保存。`;
  } catch (e) {
    validation.value = errorText(failure(e));
  } finally {
    refreshing.value = false;
  }
}
function save() {
  if (locked.value || refreshing.value || fxLoading.value) return;
  validation.value = "";
  const action =
    props.mode === "cash"
      ? "cash"
      : props.mode === "clear_opening"
        ? "clear_opening"
        : props.mode === "void"
          ? "void"
          : props.entry
            ? "replace"
            : "create";
  const id =
    action === "cash"
      ? ""
      : action === "clear_opening"
        ? props.item!.instrument.id
        : (props.entry?.id ?? newID());
  const payload: Record<string, unknown> = {
    action,
    expected_version: version.value,
    id,
  };
  if (action === "cash") {
    const row = (r: DraftCash) => ({
      channel: r.channel.trim(),
      currency: r.currency,
      amount: r.amount,
    });
    if (!cashRows.value.length || !validCashBalances(cashRows.value.map(row))) {
      validation.value =
        "每行请填写渠道、币种和非负现金余额（最多两位小数）；同一渠道和币种只能填一行。";
      return;
    }
    const changed = changedCash();
    if (!changed.length) {
      emit("close");
      return;
    }
    payload.cash_balances = changed.map(row);
    const locals = changed
      .filter((r) => r.currency === "HKD" && r.localHK)
      .map((r) => r.channel.trim());
    if (locals.length) payload.hk_local_channels = locals;
  } else if (action !== "void" && action !== "clear_opening") {
    const i = security.value;
    if (!amountOnly.value && appMode && fee.value.trim() === "") {
      validation.value = "请填写手续费，没有费用请填 0。";
      return;
    }
    if (
      !i ||
      !validDay(date.value) ||
      date.value > todayShanghai() ||
      (requiresFX.value && !positiveDecimal(fx.value, 8)) ||
      (amountOnly.value
        ? !positiveDecimal(amount.value, 2)
        : preview.value === null)
    ) {
      validation.value = "请填写有效日期、数量、价格及汇率；分红填写正金额。";
      return;
    }
    payload.entry = {
      instrument_id: i.id,
      channel: channel.value.trim() || undefined,
      kind: kind.value,
      date: date.value,
      quantity: amountOnly.value ? "0" : quantity.value,
      price: amountOnly.value ? "0" : price.value,
      fee: amountOnly.value ? "0" : fee.value,
      amount: amountOnly.value ? amount.value : "0",
      fx:
        foreign.value && nativeB.value
          ? (props.entry?.fx ?? "0")
          : foreign.value
            ? requiresFX.value || positiveDecimal(fx.value, 8)
              ? fx.value
              : "0"
            : "1",
      note: note.value,
    };
    if (
      action === "create" &&
      !basis.value.items.some((row) => row.instrument.id === i.id)
    )
      payload.security = i;
    if (props.mode === "opening") payload.replace_opening = true;
  }
  const expected = (BigInt(version.value) + 1n).toString();
  send(
    new PendingWrite<StockWriteResult>(
      `/accounts/${props.account.id}/stock-book`,
      "POST",
      payload,
    ),
    title.value,
    (r) =>
      r?.account_id === props.account.id &&
      r.id === id &&
      r.action === action &&
      r.version === expected,
    () => {
      emit("saved");
      emit("close");
    },
  );
}
</script>

<template>
  <LedgerDialog
    :title="title"
    :caption="security ? `${security.name} ${security.code}` : account.name"
    :dirty="dirty"
    @close="emit('close')"
    v-slot="{ requestClose }"
  >
    <form class="lp-form stock-trade-form" @submit.prevent="save">
      <fieldset :disabled="locked || refreshing">
        <template v-if="mode === 'void' || mode === 'clear_opening'">
          <p>
            {{
              mode === "void"
                ? "删除后会按剩余有效交易重新计算股数、成本、分红和现金。修改历史保留。"
                : "移除这条没有买入明细的旧持仓，之后可以重新填写买入日期、数量和价格。"
            }}
          </p>
          <p v-if="entry">
            {{ entry.date }} · {{ stockLabels[entry.kind] }} ·
            {{ holdingNumber(entry.amount, 2) }} {{ security?.currency }}
          </p>
        </template>
        <template v-else-if="mode === 'cash'">
          <p class="lp-field-hint">
            按券商显示的币种填写现金余额，金额不需换算。{{
              book.cash_balances?.length
                ? "只更新改动的行。"
                : "首次填写时，请列全当前余额。"
            }}
          </p>
          <div v-for="(r, n) in cashRows" :key="r.key" class="stock-cash-row">
            <label
              >券商渠道<input
                v-model="r.channel"
                name="cash-channel"
                list="stock-known-channels"
                maxlength="128"
                placeholder="例如 华泰 / 国金"
                :readonly="r.savedAmount !== undefined"
                required
            /></label>
            <label
              >币种<select
                v-model="r.currency"
                name="cash-currency"
                :disabled="r.savedAmount !== undefined"
              >
                <option v-for="ccy in cashCurrencies" :key="ccy" :value="ccy">
                  {{ currencyName[ccy] }} {{ ccy }}
                </option>
              </select></label
            >
            <label
              >现金余额<input
                v-model="r.amount"
                name="cash-amount"
                inputmode="decimal"
                placeholder="0.00"
                :autofocus="n === 0"
                required
            /></label>
            <label
              v-if="r.currency === 'HKD' && account.currency !== 'HKD'"
              style="
                grid-column: 1 / -1;
                display: flex;
                align-items: center;
                gap: 0.5rem;
              "
            >
              <template
                v-if="basis.hk_local_channels?.includes(r.channel.trim())"
                >香港本地证券 · 港股买卖和分红均用港元结算</template
              >
              <template v-else
                ><input
                  v-model="r.localHK"
                  type="checkbox"
                  style="width: auto; min-height: 0"
                />香港本地证券（港股通或仅持有 B 股请勿勾选）</template
              >
            </label>
            <button
              v-if="r.savedAmount === undefined && cashRows.length > 1"
              type="button"
              :aria-label="`移除第 ${n + 1} 行`"
              @click="cashRows.splice(n, 1)"
            >
              移除
            </button>
          </div>
          <button
            type="button"
            :disabled="cashRows.length >= 96"
            @click="addCashRow"
          >
            ＋ 添加渠道或币种
          </button>
          <p class="lp-field-hint">
            更新现金余额不产生转入或转出。已包含在余额里的历史成交不会重复扣款。
          </p>
        </template>
        <template v-else>
          <LedgerSecurityDialog
            v-if="!security"
            @selected="selected"
            @close="emit('close')"
          />
          <template v-else>
            <div class="lp-two-fields">
              <label
                >交易日期<LedgerDate
                  v-model="date"
                  name="date"
                  required
                  :max="todayShanghai()"
                  :disabled="!!entry?.event"
              /></label>
              <label v-if="amountOnly"
                >{{ kind === "tax" ? "扣税金额" : "分红金额" }}（{{
                  security.currency
                }}）<input
                  v-model="amount"
                  name="amount"
                  inputmode="decimal"
                  required
              /></label>
              <label v-else
                >数量（股）<input
                  v-model="quantity"
                  name="quantity"
                  inputmode="decimal"
                  required
                  :disabled="mode === 'opening'"
              /></label>
            </div>
            <div v-if="!amountOnly" class="lp-two-fields">
              <label
                >成交价格（{{ security.currency }}）<input
                  v-model="price"
                  name="price"
                  inputmode="decimal"
                  required
              /></label>
              <label
                >手续费（{{ security.currency }}）<input
                  v-model="fee"
                  name="fee"
                  inputmode="decimal"
                  :placeholder="appMode ? '无费用填 0' : undefined"
                  required
              /></label>
            </div>
            <p v-if="kind === 'sell' && preview" class="stock-trade-preview">
              卖出净回款
              <strong>{{ holdingNumber(preview, 2) }}</strong>
              {{ security.currency }}
            </p>
            <p v-if="localHK">香港本地证券 · 按港元结算</p>
            <div v-if="requiresFX" class="stock-fx-field">
              <label
                >结算汇率（1 {{ security.currency }} =
                {{ settlementCurrency }}）<input
                  v-model="fx"
                  name="fx"
                  inputmode="decimal"
                  required
              /></label>
              <button type="button" :disabled="fxLoading" @click="loadFX">
                {{ fxLoading ? "查询中…" : "读取参考汇率" }}
              </button>
              <small v-if="fxInfo">{{ fxInfo }}</small>
            </div>
            <p v-if="entry?.event" class="lp-field-hint">
              公告派息日
              {{
                entry.event.pay_date
              }}。修改金额后保留您的填写，自动同步不再覆盖这笔分红。
            </p>
            <p v-else-if="kind === 'tax'" class="lp-field-hint">
              红利税按现金扣除记账：冲减净分红，不改变持股数量和成本。
            </p>
            <p v-else-if="kind === 'dividend'" class="lp-field-hint">
              填写实际到账日期。系统会自动匹配同一日期的分红，已有自动分红请直接修改原记录。
            </p>
            <p
              v-if="!book.cash_date || mode === 'opening'"
              class="lp-field-hint"
            >
              初始持仓计入股票成本和收益。已包含在现金余额里的历史买入不再扣款。
            </p>
            <label
              >券商渠道{{ book.cash_balances?.length ? "" : "（选填）"
              }}<input
                v-model="channel"
                name="channel"
                list="stock-known-channels"
                maxlength="128"
                placeholder="例如 华泰 / 国金"
            /></label>
            <label
              >备注（选填）<textarea
                v-model="note"
                name="note"
                rows="2"
                maxlength="2000"
              />
            </label>
          </template>
        </template>
        <datalist id="stock-known-channels">
          <option v-for="name in channelNames" :key="name" :value="name" />
        </datalist>
        <p v-if="validation" class="lp-error" role="alert">{{ validation }}</p>
        <button
          v-if="error.includes('version_conflict')"
          type="button"
          @click="reloadBasis"
        >
          刷新依据并保留填写
        </button>
        <div class="lp-dialog-footer" v-if="security || mode === 'cash'">
          <button type="button" @click="requestClose">取消</button>
          <button
            type="submit"
            :class="
              mode === 'void' || mode === 'clear_opening'
                ? 'lp-danger-button'
                : 'lp-primary'
            "
            :disabled="fxLoading || error.includes('version_conflict')"
          >
            {{
              busy
                ? "保存中…"
                : mode === "void" || mode === "clear_opening"
                  ? "确认删除"
                  : "保存记录"
            }}
          </button>
        </div>
      </fieldset>
    </form>
  </LedgerDialog>
</template>
