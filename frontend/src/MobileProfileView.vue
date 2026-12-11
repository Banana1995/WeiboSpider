<script setup lang="ts">
import { ref } from "vue";
import type { Account } from "./ledger";
import { privacyHidden, togglePrivacy } from "./appPrivacy";
import { accountRequest, notifySessionChange, siteUser } from "./siteAccount";

defineProps<{
  accounts?: Account[];
  selectedId?: string;
  standalone?: boolean;
}>();

const emit = defineEmits<{ selectAccount: [id: string] }>();

const busy = ref(false);
const error = ref("");

async function logout() {
  if (busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await accountRequest("logout", {});
    siteUser.value = undefined;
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
  <section class="m-profile-view" aria-label="我的">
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
            · {{ accounts.length }} 个账户</template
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
        <span>轻点直达</span>
      </div>
      <div class="m-profile-accounts">
        <button
          v-for="a in accounts"
          :key="a.id"
          type="button"
          class="m-profile-account-row"
          :class="{ 'is-current': a.id === selectedId }"
          @click="emit('selectAccount', a.id)"
        >
          <span class="m-profile-account-info">
            <strong>{{ a.name }}</strong>
            <small>始于 {{ a.opening_date }}</small>
          </span>
          <span class="m-profile-account-right">
            <span class="m-ccy-pill">{{ a.currency }}</span>
            <span class="m-row-chevron" aria-hidden="true">›</span>
          </span>
        </button>
      </div>
    </section>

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
          <strong>手势交互</strong>
          <small>左右滑动切换组合、账户与底部页签，下拉刷新数据</small>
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
  </section>
</template>
