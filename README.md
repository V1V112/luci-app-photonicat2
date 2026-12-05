# 光影猫二代 LuCI 管理页

在「系统 → 光影猫二代」管理电源和机身副屏。副屏设置支持亮度上下限、两种供电模式的变暗时间、短信显示开关和条数、两个探测站点和探测协议、经典黄／霓虹／极光／落日配色，以及当前画面预览。留空的设置使用副屏自身配置。配色覆盖在当前布局上，切回「使用副屏原配置」可恢复布局原有颜色。

## 安装

从 [Releases](https://github.com/V1V112/luci-app-photonicat2/releases) 下载与你的固件包管理器对应的文件。软件包只适用于板型为 `ariaboard,photonicat2` 的光影猫二代，软件包架构为 `aarch64_generic`。固件需要提供 `pcat-manager` 和 `pcat2-display-mini`。

- opkg 固件使用 `opkg install ./luci-app-photonicat2_*_aarch64_generic.ipk`。
- apk 固件在核对发布页的 `SHA256SUMS` 后，使用 `apk add --allow-untrusted ./luci-app-photonicat2-*.apk` 安装本地包。

最低亮度、短信条数、双站点探测和配色需要新版固件配套的 `pcat2-display-mini`（包修订版 r5 或更新）。已安装旧版副屏服务时，管理页仍可使用原有控制和预览。

GitHub Actions 使用 ImmortalWrt 的 rockchip/armv8 SDK 构建。手动运行可生成测试产物，推送版本标签会将两种包及 SHA-256 校验文件发布到 GitHub Releases。
