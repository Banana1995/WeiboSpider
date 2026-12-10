<script setup lang="ts">
import { ref } from "vue";
import UserIdentity from "./UserIdentity.vue";
import { appMode } from "./appMode";
import { privacyHidden, togglePrivacy } from "./appPrivacy";
import {
  accountRequest,
  afterLogin,
  siteUser,
  notifySessionChange,
} from "./siteAccount";
const props = defineProps<{
  setupCode?: string;
  initialName?: string;
  account?: boolean;
}>();
const name = ref(props.initialName ?? ""),
  password = ref(""),
  confirm = ref(""),
  visible = ref(false),
  busy = ref(false),
  error = ref("");
async function submit() {
  if (busy.value) return;
  error.value = "";
  if (props.setupCode && password.value !== confirm.value) {
    error.value = "两次输入的密码不一致";
    return;
  }
  busy.value = true;
  try {
    if (props.account) {
      await accountRequest("logout", {});
      siteUser.value = undefined;
      notifySessionChange();
      location.replace("/login");
      return;
    }
    await accountRequest(props.setupCode ? "activate" : "login", {
      username: name.value,
      password: password.value,
      ...(props.setupCode ? { code: props.setupCode } : {}),
    });
    password.value = confirm.value = "";
    notifySessionChange();
    location.replace(
      location.pathname.replace(/\/$/, "") === "/login"
        ? afterLogin(location.search)
        : afterLogin(
            "?" +
              new URLSearchParams({
                next: location.pathname + location.search,
              }).toString(),
          ),
    );
  } catch (e) {
    error.value = e instanceof Error ? e.message : "连接失败，请重试";
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <main v-if="appMode && account" class="m-profile-page">
    <header class="m-profile-topbar">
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
      <span class="m-profile-spacer" aria-hidden="true" />
    </header>

    <div class="m-profile-body">
      <section class="m-profile-hero" aria-label="当前账号">
        <div class="m-profile-avatar" aria-hidden="true">
          {{ (siteUser?.username ?? "U").slice(0, 1).toUpperCase() }}
        </div>
        <div class="m-profile-id">
          <strong>{{ siteUser?.username ?? "已登录用户" }}</strong>
          <span>观价 · 个人投资账本</span>
        </div>
      </section>

      <section class="m-profile-group" aria-label="偏好与状态">
        <div class="m-profile-row">
          <div class="m-profile-row-text">
            <strong>隐私遮罩模式</strong>
            <small>开启后自动隐藏总资金、市值与盈亏金额</small>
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
        <div class="m-profile-row">
          <div class="m-profile-row-text">
            <strong>数据同步</strong>
            <small>与网页端实时共享账本数据</small>
          </div>
          <span class="m-profile-value">线上实时</span>
        </div>
        <div class="m-profile-row">
          <div class="m-profile-row-text">
            <strong>账户切换手势</strong>
            <small>在账本页面左右滑动即可切换账户</small>
          </div>
          <span class="m-profile-value">已开启</span>
        </div>
      </section>

      <p v-if="error" role="alert" class="m-profile-error">{{ error }}</p>

      <form class="m-profile-logout-form" @submit.prevent="submit">
        <button class="m-profile-logout" :disabled="busy">
          {{ busy ? "正在退出…" : "退出登录" }}
        </button>
      </form>
    </div>
  </main>
  <main v-else-if="appMode" class="m-auth-page">
    <section class="m-auth-body" aria-label="账户登录">
      <div class="m-auth-brand">
        <img src="/guanjia.svg" width="44" height="44" alt="" />
        <div>
          <h1>{{ setupCode ? "设置账户密码" : "观价 · 投资账本" }}</h1>
          <p>
            {{
              setupCode
                ? "设置登录密码，完成后自动进入账本"
                : "登录查看你的资产、持仓与收益曲线"
            }}
          </p>
        </div>
      </div>
      <form class="m-auth-form" @submit.prevent="submit">
        <label class="m-auth-field" for="site-name">
          <span>用户名</span>
          <input
            id="site-name"
            v-model="name"
            autocomplete="username"
            autocapitalize="none"
            spellcheck="false"
            maxlength="32"
            placeholder="请输入用户名"
            :readonly="!!setupCode"
            required
          />
        </label>
        <label class="m-auth-field" for="site-password">
          <span>{{ setupCode ? "新密码" : "密码" }}</span>
          <div class="m-auth-password">
            <input
              id="site-password"
              v-model="password"
              :type="visible ? 'text' : 'password'"
              :autocomplete="setupCode ? 'new-password' : 'current-password'"
              :minlength="setupCode ? 12 : undefined"
              placeholder="请输入密码"
              required
            />
            <button
              type="button"
              :aria-pressed="visible"
              @click="visible = !visible"
            >
              {{ visible ? "隐藏" : "显示" }}
            </button>
          </div>
        </label>
        <template v-if="setupCode">
          <small class="m-auth-hint"
            >至少 12 个字符，建议使用密码管理器。</small
          >
          <label class="m-auth-field" for="site-confirm">
            <span>确认新密码</span>
            <input
              id="site-confirm"
              v-model="confirm"
              type="password"
              autocomplete="new-password"
              placeholder="再次输入密码"
              required
            />
          </label>
        </template>
        <p v-if="error" role="alert" class="m-profile-error">{{ error }}</p>
        <button class="m-auth-submit" :disabled="busy">
          {{ busy ? "正在登录…" : setupCode ? "设置密码并登录" : "登录" }}
        </button>
      </form>
      <p v-if="!setupCode" class="m-auth-foot">
        首次使用请通过站主提供的一次性链接完成初始化。
      </p>
    </section>
  </main>
  <main v-else class="passport">
    <section
      class="passport-panel"
      :aria-label="account ? '我的账户' : '账户登录'"
    >
      <div class="passport-brand">
        <img src="/guanjia.svg" width="32" height="32" alt="" />观价
      </div>
      <h1>
        {{ account ? "我的账户" : setupCode ? "设置账户密码" : "登录观价" }}
      </h1>
      <p>
        {{
          account
            ? "你正在使用自己的工作空间。"
            : setupCode
              ? "为你的账户设置密码，以后使用用户名和密码登录。"
              : "登录后查看你的行情、投资账本和税务资料。"
        }}
      </p>
      <form @submit.prevent="submit">
        <template v-if="account"
          ><dl>
            <dt>当前账户</dt>
            <dd v-if="siteUser">
              <UserIdentity :username="siteUser.username" />
            </dd>
          </dl>
          <a class="passport-back" href="/">返回工作空间</a></template
        >
        <template v-else>
          <label for="site-name">用户名</label
          ><input
            id="site-name"
            v-model="name"
            autocomplete="username"
            autocapitalize="none"
            spellcheck="false"
            maxlength="32"
            :readonly="!!setupCode"
            required
          />
          <label for="site-password">{{ setupCode ? "新密码" : "密码" }}</label>
          <div class="passport-password">
            <input
              id="site-password"
              v-model="password"
              :type="visible ? 'text' : 'password'"
              :autocomplete="setupCode ? 'new-password' : 'current-password'"
              :minlength="setupCode ? 12 : undefined"
              required
            /><button
              type="button"
              :aria-pressed="visible"
              @click="visible = !visible"
            >
              {{ visible ? "隐藏" : "显示" }}
            </button>
          </div>
          <template v-if="setupCode"
            ><small>至少 12 个字符，可使用密码管理器生成。</small
            ><label for="site-confirm">确认新密码</label
            ><input
              id="site-confirm"
              v-model="confirm"
              type="password"
              autocomplete="new-password"
              required
          /></template>
        </template>
        <p v-if="error" role="alert" class="passport-error">{{ error }}</p>
        <button class="passport-submit" :disabled="busy">
          {{
            busy
              ? "请稍候…"
              : account
                ? "退出登录"
                : setupCode
                  ? "设置密码并登录"
                  : "登录"
          }}
        </button>
      </form>
      <p v-if="!account && !setupCode" class="passport-help">
        首次使用？请打开站主提供的密码设置链接。
      </p>
    </section>
  </main>
</template>
<style scoped>
.passport {
  min-height: 100svh;
  display: grid;
  place-items: center;
  padding: 28px 18px;
  background: #f2f5f7;
  color: #192e41;
  font-family: var(--workspace-font, system-ui);
}
.passport-panel {
  width: min(100%, 414px);
  padding: 36px clamp(22px, 5vw, 42px);
  background: white;
  border-top: 4px solid #305974;
  border-radius: 4px 4px 12px 12px;
  box-shadow: 0 12px 44px #29496314;
}
.passport-brand {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  font-size: 18px;
  font-weight: 700;
  color: #0f1f38;
}
.passport-brand img {
  display: block;
  width: 32px;
  height: 32px;
  flex-shrink: 0;
  border-radius: 8px;
}
.passport h1 {
  margin: 30px 0 8px;
  font-size: 1.9rem;
  line-height: 1.25;
}
.passport p,
.passport small,
.passport dt {
  color: #506575;
  line-height: 1.6;
}
.passport p {
  font-size: 0.9rem;
  margin: 0 0 22px;
}
.passport form {
  display: grid;
  gap: 7px;
}
.passport label {
  margin-top: 9px;
  font-weight: 600;
  font-size: 0.9rem;
}
.passport input {
  width: 100%;
  min-width: 0;
  padding: 11px 13px;
  border: 1px solid #98aab5;
  border-radius: 5px;
  color: inherit;
  background: #fff;
}
.passport input:focus-visible,
.passport button:focus-visible,
.passport a:focus-visible {
  outline: 3px solid #6295ba;
  outline-offset: 2px;
}
.passport-password {
  position: relative;
}
.passport-password input {
  padding-right: 58px;
}
.passport-password button {
  position: absolute;
  inset: 2px 3px 2px auto;
  background: transparent;
  border: 0;
  color: #305974;
  padding: 0 10px;
}
.passport-submit {
  margin-top: 16px;
  padding: 12px;
  border: 0;
  border-radius: 5px;
  background: #305974;
  color: #fff;
  font-weight: 650;
}
.passport-submit:disabled {
  opacity: 0.65;
}
.passport .passport-error {
  color: #a32732;
  margin: 8px 0 0;
}
.passport .passport-help {
  margin: 22px 0 0;
  font-size: 0.8rem;
}
.passport dd {
  --avatar-size: 40px;
  margin: 6px 0 2px;
  font-size: 1.2rem;
  font-weight: 600;
}
.passport-back {
  text-decoration: underline;
}

/* ---------- Mobile App Native Profile (/account) ---------- */
.m-profile-page {
  min-height: 100dvh;
  background: #f4f6f9;
  color: #0f172a;
  font-family: var(
    --workspace-font,
    -apple-system,
    BlinkMacSystemFont,
    sans-serif
  );
}

.m-profile-topbar {
  position: sticky;
  top: 0;
  z-index: 10;
  display: grid;
  grid-template-columns: 76px 1fr 76px;
  align-items: center;
  min-height: 52px;
  padding: calc(env(safe-area-inset-top, 0px) + 6px) 12px 6px;
  background: rgba(244, 246, 249, 0.94);
  backdrop-filter: blur(12px);
  -webkit-backdrop-filter: blur(12px);
}

.m-profile-topbar h1 {
  margin: 0;
  text-align: center;
  font-size: 16px;
  font-weight: 700;
  color: #0f172a;
}

.m-profile-back {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  color: #1d4ed8;
  font-size: 15px;
  font-weight: 600;
  text-decoration: none;
  padding: 6px 4px;
}

.m-profile-body {
  padding: 12px 16px calc(env(safe-area-inset-bottom, 0px) + 28px);
  display: grid;
  gap: 16px;
}

.m-profile-hero {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 20px 18px;
  border-radius: 16px;
  background: linear-gradient(155deg, #0f1f38 0%, #173056 100%);
  color: #ffffff;
  box-shadow: 0 8px 22px rgba(15, 31, 56, 0.14);
}

.m-profile-avatar {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 52px;
  height: 52px;
  border-radius: 16px;
  background: rgba(255, 255, 255, 0.16);
  color: #ffffff;
  font-size: 22px;
  font-weight: 700;
  flex-shrink: 0;
}

.m-profile-id {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.m-profile-id strong {
  font-size: 18px;
  font-weight: 700;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.m-profile-id span {
  font-size: 12px;
  color: rgba(226, 232, 240, 0.8);
}

.m-profile-group {
  border-radius: 14px;
  background: #ffffff;
  border: 1px solid #e8ecf2;
  overflow: hidden;
}

.m-profile-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 15px 16px;
  border-bottom: 1px solid #e8ecf2;
}

.m-profile-row:last-child {
  border-bottom: 0;
}

.m-profile-row-text {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.m-profile-row-text strong {
  font-size: 15px;
  font-weight: 600;
  color: #0f172a;
}

.m-profile-row-text small {
  font-size: 12px;
  color: #64748b;
}

.m-profile-value {
  flex-shrink: 0;
  font-size: 13px;
  font-weight: 600;
  color: #64748b;
}

.m-switch {
  position: relative;
  width: 48px;
  height: 28px;
  padding: 2px;
  border: 0;
  border-radius: 999px;
  background: #cbd5e1;
  flex-shrink: 0;
  transition: background-color 0.18s ease;
}

.m-switch[aria-checked="true"] {
  background: #1d4ed8;
}

.m-switch-thumb {
  display: block;
  width: 24px;
  height: 24px;
  border-radius: 999px;
  background: #ffffff;
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.22);
  transition: transform 0.18s ease;
}

.m-switch[aria-checked="true"] .m-switch-thumb {
  transform: translateX(20px);
}

.m-profile-logout-form {
  margin-top: 4px;
}

.m-profile-logout {
  width: 100%;
  height: 48px;
  border: 1px solid #e8ecf2;
  border-radius: 14px;
  background: #ffffff;
  color: #d93025;
  font-size: 15px;
  font-weight: 650;
}

.m-profile-logout:active {
  background: #fef2f2;
}

.m-profile-error {
  margin: 0;
  padding: 10px 14px;
  border-radius: 10px;
  background: #fef2f2;
  color: #b91c1c;
  font-size: 13px;
}

/* ---------- Mobile App Native Login (/login) ---------- */
.m-auth-page {
  min-height: 100dvh;
  background: #ffffff;
  color: #0f172a;
  padding: calc(env(safe-area-inset-top, 0px) + 48px) 24px
    calc(env(safe-area-inset-bottom, 0px) + 32px);
  font-family: var(
    --workspace-font,
    -apple-system,
    BlinkMacSystemFont,
    sans-serif
  );
}

.m-auth-body {
  max-width: 420px;
  margin: 0 auto;
}

.m-auth-brand {
  display: flex;
  align-items: center;
  gap: 14px;
  margin-bottom: 36px;
}

.m-auth-brand img {
  display: block;
  width: 44px;
  height: 44px;
  border-radius: 12px;
  flex-shrink: 0;
}

.m-auth-brand h1 {
  margin: 0;
  font-size: 22px;
  font-weight: 700;
  color: #0f1f38;
}

.m-auth-brand p {
  margin: 4px 0 0;
  font-size: 13px;
  color: #64748b;
}

.m-auth-form {
  display: grid;
  gap: 18px;
}

.m-auth-field {
  display: grid;
  gap: 7px;
}

.m-auth-field span {
  font-size: 13px;
  font-weight: 600;
  color: #334155;
}

.m-auth-field input {
  width: 100%;
  height: 48px;
  padding: 0 14px;
  border: 1px solid #d5dde7;
  border-radius: 12px;
  background: #f8fafc;
  color: #0f172a;
  font-size: 16px;
}

.m-auth-field input:focus {
  outline: none;
  border-color: #1d4ed8;
  background: #ffffff;
}

.m-auth-password {
  position: relative;
}

.m-auth-password input {
  padding-right: 60px;
}

.m-auth-password button {
  position: absolute;
  inset: 0 4px 0 auto;
  padding: 0 12px;
  border: 0;
  background: transparent;
  color: #475569;
  font-size: 13px;
  font-weight: 600;
}

.m-auth-hint {
  margin: -10px 0 0;
  font-size: 12px;
  color: #64748b;
}

.m-auth-submit {
  margin-top: 8px;
  height: 50px;
  border: 0;
  border-radius: 14px;
  background: #0f1f38;
  color: #ffffff;
  font-size: 16px;
  font-weight: 650;
}

.m-auth-submit:disabled {
  opacity: 0.6;
}

.m-auth-foot {
  margin: 28px 0 0;
  text-align: center;
  font-size: 12px;
  color: #94a3b8;
}
</style>
