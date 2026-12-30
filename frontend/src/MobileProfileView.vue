<script setup lang="ts">
import { computed, nextTick, ref } from "vue";
import {
  all,
  errorText,
  failure,
  setAccountArchived,
  type Account,
} from "./ledger";
import { validPortfolio, type Portfolio } from "./ledgerPortfolios";
import { privacyHidden, togglePrivacy } from "./appPrivacy";
import {
  accountRequest,
  notifySessionChange,
  sessionExpired,
  siteUser,
} from "./siteAccount";
import LedgerDialog from "./LedgerDialog.vue";

const props = defineProps<{
  accounts?: Account[];
  selectedId?: string;
  standalone?: boolean;
  inSheet?: boolean;
}>();

const emit = defineEmits<{
  selectAccount: [id: string];
  openArchived: [id: string];
  archivedChanged: [event: { id: string; archived: boolean }];
}>();

const busy = ref(false);
const error = ref("");
const managing = ref(false);
const archiveCandidate = ref<Account | null>(null);
const archivedSheetOpen = ref(false);
const archivingId = ref("");
const archiveError = ref("");
const portfolios = ref<Portfolio[]>([]);
const portfoliosLoaded = ref(false);

const activeAccounts = computed(() =>
  (props.accounts ?? []).filter((a) => !a.archived),
);
const archivedAccounts = computed(() =>
  (props.accounts ?? []).filter((a) => Boolean(a.archived)),
);

async function ensurePortfolios() {
  if (portfoliosLoaded.value) return;
  try {
    const items = await all<Portfolio>(
      "/portfolios",
      new AbortController().signal,
    );
    if (items.every((p) => validPortfolio(p))) {
      portfolios.value = items;
      portfoliosLoaded.value = true;
    }
  } catch {
    portfolios.value = [];
  }
}

function portfolioNames(accountId: string): string[] {
  return portfolios.value
    .filter((p) => p.account_ids.includes(accountId))
    .map((p) => p.name);
}

function openArchivedSheet() {
  archiveError.value = "";
  archivedSheetOpen.value = true;
  void ensurePortfolios();
}

function promptArchive(account: Account) {
  archiveError.value = "";
  archiveCandidate.value = account;
  void ensurePortfolios();
}

async function confirmArchive() {
  const target = archiveCandidate.value;
  if (!target || archivingId.value) return;
  archivingId.value = target.id;
  archiveError.value = "";
  try {
    await setAccountArchived(target, true);
    archiveCandidate.value = null;
    if (activeAccounts.value.length <= 1) managing.value = false;
    emit("archivedChanged", { id: target.id, archived: true });
  } catch (e) {
    archiveError.value = errorText(failure(e));
  } finally {
    archivingId.value = "";
  }
}

async function restoreAccount(account: Account) {
  if (archivingId.value) return;
  archivingId.value = account.id;
  archiveError.value = "";
  try {
    await setAccountArchived(account, false);
    if (archivedAccounts.value.length <= 1) archivedSheetOpen.value = false;
    emit("archivedChanged", { id: account.id, archived: false });
  } catch (e) {
    archiveError.value = errorText(failure(e));
  } finally {
    archivingId.value = "";
  }
}

async function inspectArchived(account: Account) {
  archivedSheetOpen.value = false;
  await nextTick();
  emit("openArchived", account.id);
}

async function logout() {
  if (busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await accountRequest("logout", {});
    siteUser.value = undefined;
    sessionExpired.value = false;
    notifySessionChange();
    const previewQuery =
      new URLSearchParams(location.search).get("app") === "1";
    location.replace(
      previewQuery
        ? "/login?app=1&next=%2Fledger%3Fapp%3D1"
        : "/login?next=%2Fledger",
    );
  } catch (e) {
    error.value = e instanceof Error ? e.message : "退出失败，请重试";
    busy.value = false;
  }
}
</script>

<template>
  <section
    class="m-profile-view"
    :class="{ 'm-profile-in-sheet': inSheet }"
    aria-label="我的"
  >
    <div v-if="standalone" class="m-profile-standalone-bar">
      <a class="m-profile-back" href="/ledger?app=1" aria-label="返回账本">
        <svg
          viewBox="0 0 20 20"
          width="20"
          height="20"
          fill="none"
          aria-hidden="true"
        >
          <path
            d="M12.5 4.5L7 10l5.5 5.5"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
          />
        </svg>
        <span>账本</span>
      </a>
      <h1>我的</h1>
      <span aria-hidden="true" />
    </div>

    <div class="m-glass-hero m-profile-card">
      <div class="m-profile-badge" aria-hidden="true">
        {{ (siteUser?.username ?? "U").slice(0, 1).toUpperCase() }}
      </div>
      <div class="m-profile-meta">
        <strong>{{ siteUser?.username ?? "已登录用户" }}</strong>
        <span>
          观价 · 个人投资账本<template v-if="accounts?.length">
            · {{ activeAccounts.length }} 个活跃账户</template
          ><template v-if="archivedAccounts.length">
            · {{ archivedAccounts.length }} 个已归档</template
          >
        </span>
      </div>
    </div>

    <section
      v-if="accounts?.length"
      class="m-glass-panel m-profile-section"
      aria-label="我的投资账户"
    >
      <div class="m-panel-header">
        <h3>我的账户</h3>
        <button
          v-if="activeAccounts.length"
          type="button"
          class="m-panel-action"
          data-test="profile-manage-accounts"
          @click="managing = !managing"
        >
          {{ managing ? "完成" : "归档管理" }}
        </button>
        <span v-else>全部已归档</span>
      </div>
      <div v-if="activeAccounts.length" class="m-profile-accounts">
        <div
          v-for="a in activeAccounts"
          :key="a.id"
          class="m-profile-account-item"
        >
          <button
            type="button"
            class="m-profile-account-row"
            :class="{ 'is-current': a.id === selectedId }"
            @click="managing ? promptArchive(a) : emit('selectAccount', a.id)"
          >
            <span class="m-profile-account-info">
              <strong>{{ a.name }}</strong>
              <small>始于 {{ a.opening_date }}</small>
            </span>
            <span class="m-profile-account-right">
              <span class="m-ccy-pill">{{ a.currency }}</span>
              <span
                v-if="managing"
                class="m-archive-pill-btn"
                :aria-label="`归档${a.name}`"
                >归档</span
              >
              <span v-else class="m-row-chevron" aria-hidden="true">›</span>
            </span>
          </button>
        </div>
      </div>
      <p v-else class="m-profile-empty-note">
        所有账户均已归档，可在下方「已归档账户」随时查看或恢复。
      </p>
    </section>

    <button
      v-if="accounts?.length"
      type="button"
      class="m-glass-panel m-archived-entry"
      data-test="profile-archived-entry"
      @click="openArchivedSheet"
    >
      <span class="m-archived-entry-left">
        <strong>已归档账户</strong>
        <small>归档后隐藏展示，仍正常计入组合收益</small>
      </span>
      <span class="m-archived-entry-right">
        <span
          class="m-archived-count"
          :class="{ 'has-items': archivedAccounts.length > 0 }"
        >
          {{ archivedAccounts.length }} 个
        </span>
        <span class="m-row-chevron" aria-hidden="true">›</span>
      </span>
    </button>

    <section class="m-glass-panel m-profile-section" aria-label="偏好设置">
      <div class="m-panel-header">
        <h3>偏好与体验</h3>
      </div>
      <div class="m-pref-row">
        <div class="m-pref-text">
          <strong>隐私遮罩</strong>
          <small>隐藏总资金、持仓市值与盈亏金额</small>
        </div>
        <button
          type="button"
          role="switch"
          class="m-switch"
          :aria-checked="privacyHidden"
          aria-label="切换隐私遮罩模式"
          @click="togglePrivacy"
        >
          <span class="m-switch-thumb" />
        </button>
      </div>
      <div class="m-pref-row">
        <div class="m-pref-text">
          <strong>导航与手势</strong>
          <small>底部悬浮双岛切换视角与账户，下拉刷新数据</small>
        </div>
        <span class="m-pref-tag">已开启</span>
      </div>
      <div class="m-pref-row">
        <div class="m-pref-text">
          <strong>云端同步</strong>
          <small>与网页端投资账本实时同步</small>
        </div>
        <span class="m-pref-tag">实时</span>
      </div>
    </section>

    <p v-if="error" role="alert" class="m-profile-error">{{ error }}</p>

    <button
      type="button"
      class="m-glass-panel m-logout-btn"
      :disabled="busy"
      @click="logout"
    >
      {{ busy ? "正在退出…" : "退出登录" }}
    </button>

    <LedgerDialog
      v-if="archiveCandidate"
      title="归档账户"
      :caption="`${archiveCandidate.name} · ${archiveCandidate.currency}`"
      :show-write-status="false"
      @close="archiveCandidate = null"
    >
      <div
        class="lp-dialog-body m-sheet-body"
        data-test="archive-confirm-sheet"
      >
        <p class="m-sheet-note">
          归档「{{
            archiveCandidate.name
          }}」后，该账户将从首页持仓、收益与记录的切换列表中隐藏。
        </p>
        <p
          v-if="portfolioNames(archiveCandidate.id).length"
          class="m-sheet-note m-sheet-note-accent"
        >
          该账户已加入组合「{{
            portfolioNames(archiveCandidate.id).join("、")
          }}」：归档不会影响组合总收益与成员贡献展示。
        </p>
        <p v-else class="m-sheet-note">
          归档不会删除历史数据；若纳入账户组合，仍会正常参与组合收益计算，并可随时在「我的
          → 已归档账户」查看或恢复。
        </p>
        <p v-if="archiveError" class="lp-error" role="alert">
          {{ archiveError }}
        </p>
        <div class="m-confirm-actions">
          <button
            type="button"
            class="m-btn-ghost"
            :disabled="Boolean(archivingId)"
            @click="archiveCandidate = null"
          >
            取消
          </button>
          <button
            type="button"
            class="m-btn-solid"
            :disabled="Boolean(archivingId)"
            data-test="confirm-archive-btn"
            @click="confirmArchive"
          >
            {{ archivingId ? "归档中…" : "确认归档" }}
          </button>
        </div>
      </div>
    </LedgerDialog>

    <LedgerDialog
      v-if="archivedSheetOpen"
      title="已归档账户"
      :caption="
        archivedAccounts.length
          ? `共 ${archivedAccounts.length} 个 · 点击可查看历史数据`
          : '暂无已归档账户'
      "
      :show-write-status="false"
      @close="archivedSheetOpen = false"
    >
      <div
        class="lp-dialog-body m-sheet-body"
        data-test="archived-accounts-sheet"
      >
        <p v-if="archiveError" class="lp-error" role="alert">
          {{ archiveError }}
        </p>
        <div v-if="archivedAccounts.length" class="m-archived-list">
          <div v-for="a in archivedAccounts" :key="a.id" class="m-archived-row">
            <button
              type="button"
              class="m-archived-row-main"
              :disabled="Boolean(archivingId)"
              :aria-label="`查看已归档账户${a.name}`"
              @click="inspectArchived(a)"
            >
              <span class="m-archived-row-title">
                <strong>{{ a.name }}</strong>
                <span class="m-ccy-pill">{{ a.currency }}</span>
              </span>
              <span class="m-archived-row-meta">
                <span>始于 {{ a.opening_date }}</span>
                <template v-if="a.archived_at">
                  <span>·</span>
                  <span>归档于 {{ a.archived_at.slice(0, 10) }}</span>
                </template>
              </span>
              <span
                v-if="portfolioNames(a.id).length"
                class="m-archived-portfolios"
              >
                所属组合：{{ portfolioNames(a.id).join("、") }}
              </span>
            </button>
            <button
              type="button"
              class="m-restore-btn"
              :disabled="Boolean(archivingId)"
              :aria-label="`恢复${a.name}`"
              @click="restoreAccount(a)"
            >
              {{ archivingId === a.id ? "恢复中…" : "恢复" }}
            </button>
          </div>
        </div>
        <div v-else class="m-empty-inline">
          还没有已归档账户。点击「我的账户」右上角「归档管理」即可归档不再活跃的账户。
        </div>
      </div>
    </LedgerDialog>
  </section>
</template>
