import { computed, reactive, ref } from "vue";
import type { AccountChannels, AccountRecord } from "./accountRecords";
import type { Currency } from "./ledger";
import { channelAssetsTotal, maxAccountChannels } from "./ledgerChannels";

// Existing names are stable keys. A new channel keeps its numeric key while
// its name is being typed, even if it is blank or duplicates another name.
type Key = string | number;
type Amounts = Partial<Record<Currency, string>>;
interface Edit {
  key: Key;
  name: string;
  amounts: Amounts;
}
interface Draft {
  active: Key | null;
  totals: Amounts;
  edits: Edit[];
}
interface Row {
  key: Key;
  name: string;
  amount: string;
  previous?: string;
  entered: boolean;
}

export function useLedgerAssetDraft(
  record: () => AccountRecord | undefined,
  history: () => AccountChannels | undefined,
  currency: () => Currency,
  accountCurrency: () => Currency,
) {
  const state = ref<Draft>({ active: null, totals: {}, edits: [] });
  let nextKey = 0;
  const editing = computed(() => !!record());
  // Editing starts from the record itself, never another snapshot on its day.
  const baseline = computed(() =>
    editing.value ? (record()?.channel_assets ?? []) : (history()?.items ?? []),
  );
  const sourceDate = computed(() => record()?.date ?? history()?.source_date);
  // /channels returns values in the account's reporting currency; the loaded
  // record's own channel_assets are in its original recording currency.
  const sourceCurrency = computed(
    () => record()?.currency ?? accountCurrency(),
  );
  const sameCurrency = computed(() => currency() === sourceCurrency.value);
  const direct = computed(
    () =>
      state.value.totals[currency()] ??
      (sameCurrency.value ? record()?.total_assets : null) ??
      "",
  );

  const rows = computed(() => {
    const result = new Map<Key, Row>();
    for (const { name, amount } of baseline.value) {
      result.set(name, {
        key: name,
        name,
        previous: amount,
        amount: sameCurrency.value ? amount : "",
        entered: false,
      });
    }
    for (const edit of state.value.edits) {
      const row = result.get(edit.key);
      const typed = edit.amounts[currency()];
      result.set(edit.key, {
        ...row,
        key: edit.key,
        name: edit.name.trim(),
        amount: typed ?? row?.amount ?? "",
        entered: typed !== undefined,
      });
    }
    return [...result.values()];
  });
  const active = computed(() =>
    rows.value.find((row) => row.key === state.value.active),
  );
  const choices = computed(() => {
    const names = new Map<Key, string>();
    for (const item of history()?.items ?? []) names.set(item.name, item.name);
    for (const name of history()?.names ?? []) names.set(name, name);
    // Typing a stock-journal suggestion via ＋ should not display it twice.
    const includedKeys = new Set(rows.value.map((row) => row.key));
    for (const row of rows.value) {
      if (typeof row.key === "number" && !includedKeys.has(row.name))
        names.delete(row.name);
    }
    for (const row of rows.value) names.set(row.key, row.name);
    return [...names].map(([key, name]) => ({ key, name }));
  });
  // One source for the visible reconciliation and the outgoing complete snapshot.
  const items = computed(() =>
    rows.value.map(({ name, amount }) => ({ name, amount })),
  );
  const sum = computed(() => channelAssetsTotal(items.value));

  function reset() {
    state.value = {
      active: record()?.channel_assets?.[0]?.name ?? null,
      totals: {},
      edits: [],
    };
    nextKey = 0;
  }
  function editFor(key: Key) {
    let edit = state.value.edits.find((item) => item.key === key);
    if (!edit) {
      state.value.edits.push({
        key,
        name: typeof key === "string" ? key : "",
        amounts: {},
      });
      edit = state.value.edits[state.value.edits.length - 1]!;
    }
    return edit;
  }
  function select(key: Key | null) {
    if (
      key !== null &&
      !rows.value.some((row) => row.key === key) &&
      rows.value.length >= maxAccountChannels
    )
      return;
    if (key !== null) {
      // Amount-first entry: assign the user's typed amount to their first
      // channel once. A loaded total is not a channel balance.
      const first = state.value.active === null && !state.value.edits.length;
      const edit = editFor(key);
      const typed = state.value.totals[currency()];
      if (first && typed) edit.amounts[currency()] = typed;
    }
    state.value.active = key;
  }
  function setAmount(value: string) {
    const key = state.value.active;
    if (key === null) state.value.totals[currency()] = value;
    else editFor(key).amounts[currency()] = value;
  }
  function setName(value: string) {
    if (typeof state.value.active === "number")
      editFor(state.value.active).name = value;
  }
  const rawName = computed(
    () =>
      state.value.edits.find((edit) => edit.key === state.value.active)?.name ??
      "",
  );
  function undo() {
    const row = active.value;
    if (!row) return;
    if (row.previous !== undefined) {
      // Restoring uses the live, dated reference, not a copied amount that
      // could accidentally survive a change of business date or currency.
      delete editFor(row.key).amounts[currency()];
    } else {
      state.value.edits = state.value.edits.filter(
        (edit) => edit.key !== row.key,
      );
      state.value.active =
        state.value.edits.at(-1)?.key ??
        record()?.channel_assets?.[0]?.name ??
        null;
    }
  }
  return reactive({
    state,
    editing,
    sourceDate,
    sourceCurrency,
    sameCurrency,
    direct,
    active,
    rawName,
    choices,
    rows,
    items,
    sum,
    reset,
    select,
    add: () =>
      select(
        state.value.edits.find(
          (edit) => typeof edit.key === "number" && !edit.name.trim(),
        )?.key ?? ++nextKey,
      ),
    setAmount,
    setName,
    undo,
  });
}
