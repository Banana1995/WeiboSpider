# 投资账本 Android 安装包

自用的 Android 外壳，把已部署的账本页面包成可安装的 App。

- **加载地址**：`https://gaomanyi.site/ledger?app=1`
- **应用 ID**：`site.gaomanyi.ledger`
- **技术栈**：Capacitor 8 + Android WebView

## 为什么这样打包

账本前端仍是同一个 Vue 应用，App 只负责用系统 WebView 打开线上页面：

- 与网站**同源**，登录 cookie（`__Host-site_session`）、`/api/platform/ledger/...` 相对路径、同源写保护都照旧，后端零改动。
- 不引入 CORS、不需要额外鉴权方案。
- 页面更新在重新加载线上页面后生效；系统返回键等原生功能变更需要安装新 APK。
- 上架应用商店才需要 App 备案与审核；自己安装、自己使用不触发。

代价：打开时需要网络，页面体验仍受移动端适配程度限制。

## 构建

```bash
cd mobile
./build-apk.sh
```

产物：`mobile/android/app/build/outputs/apk/debug/app-debug.apk`

首次构建的环境要求：

```bash
brew install --cask android-commandlinetools
brew install openjdk@21
export ANDROID_HOME=/opt/homebrew/share/android-commandlinetools
sdkmanager "platform-tools" "platforms;android-36" "build-tools;36.0.0"
```

必须用 **JDK 21**：Capacitor 8 的 Android 模块按 Java 21 编译，JDK 17 会报「无效的源发行版：21」。`build-apk.sh` 会自动探测常见安装路径。

`android/local.properties` 里的 `sdk.dir` 指向本机 SDK 路径（已被 git 忽略）。

## 安装

```bash
adb install -r mobile/android/app/build/outputs/apk/debug/app-debug.apk
```

或把 APK 传到手机，允许「安装未知来源应用」后手动安装。

调试签名会随本机 `~/.android/debug.keystore` 重建而变化；覆盖安装时如果签名不一致，先卸载旧版。

## App 精简模式

页面检测到以下任一条件即进入精简布局，桌面网页不受影响：

- URL 带 `?app=1`（安装包的启动地址）；
- User-Agent 含 `LedgerApp`（Capacitor `appendUserAgent`）。`?app=0` 可显式切换到网页版。

App 默认打开持仓页，底部可切换组合、持仓、收益、记录和我的。

## Android 系统返回键（1.1.0 起）

`MainActivity` 通过 AndroidX `OnBackPressedDispatcher` 接管系统返回。WebView 有历史时退一步，网页通过 `popstate` 关闭详情或返回上级标签页；没有历史时交还系统。详情弹窗与上一页 URL 相同，不能按 URL 是否变化判断能否返回。

回归时用新安装的 APK 和隔离测试数据，使用 Android 系统返回键或 `adb shell input keyevent KEYCODE_BACK`，核对持股详情 → 持仓、记录详情 → 记录 → 持仓、收益 → 持仓、手动关闭后再次打开详情，以及根页退到后台。仅调用浏览器的 `page.goBack()` 不能验证原生返回键回调。

## 验证记录（2026-12-10）

在 Android 36 模拟器（320×640dp，mdpi）上验证：

- debug APK 安装、启动正常，加载线上 `https://gaomanyi.site/ledger`，TLS 与 `__Host-site_session` cookie 均正常。
- 登录页、账本页、账户切换、总资产、持仓卡片、「记一笔」弹窗、证券搜索全部可用，无横向溢出。
- 用指向本地隔离后端的同款包走完了登录 → 账本 → 展开持仓 → 买入表单的完整路径。

手机视口回归（Playwright，390×844，隔离后端）：

```bash
cd frontend
npm run test:mobile-e2e
```

## 已知限制

- 需要联网；断网时显示占位页。
- 不加离线缓存，数据始终以服务端为准。
- 返回键走 WebView 历史，退到根页面再按才退出 App。
- 未做推送、生物识别解锁、本地记账草稿；需要时再逐个加插件。
- 如果将来要上架应用商店，需要 App 备案、软著和正式签名，与「自用」是两套流程。
