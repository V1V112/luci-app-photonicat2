# 光影猫二代管理套件

在「系统 → 光影猫二代设备管理」中，「电源管理」标签页用于设置充电上限和电源策略，「设备控制」标签页用于管理指示灯、蜂鸣器和风扇，「机身副屏」标签页用于调整显示。套件在同一仓库维护并构建三个包。

| 包名 | 功能 |
| --- | --- |
| `pcat-manager` | PMU 服务、充电上限和电源读数 |
| `pcat2-display-mini` | 副屏绘制、背光调节和短信 |
| `luci-app-photonicat2` | LuCI 管理页、设置与预览 |

## 安装或升级

从 [Releases](https://github.com/V1V112/luci-app-photonicat2/releases) 下载同一个版本中、与你的包管理器匹配的三个文件。硬件必须是板型 `ariaboard,photonicat2` 的光影猫二代，包架构为 `aarch64_generic`。设备的固件需要已有 PMU 驱动 `kmod-photonicat-pm`，以及用于副屏数据和短信的 `luci-app-mt5700m` 和 `mt5700m-transport`。

在只含本次下载文件的目录中安装三包。apk 本地安装前先用发布页提供的 `SHA256SUMS` 核对文件。

```sh
# opkg 固件
opkg install ./pcat-manager_*.ipk ./pcat2-display-mini_*.ipk ./luci-app-photonicat2_*.ipk

# apk 固件
apk add --allow-untrusted ./pcat-manager-*.apk ./pcat2-display-mini-*.apk ./luci-app-photonicat2-*.apk
```

首次安装后，电源管理和副屏服务默认启动并随系统开机启动。可在 LuCI 中分别停用。原有 UCI 设置和副屏布局由各自的软件包保留。

## 风扇管理

「设备控制」标签页显示主板温度、风扇转速和档位。首次应用风扇设置前沿用设备原有的温控。应用后由电源管理服务执行自动调速或手动档位，高温和温度读数缺失时使用最高档。已接管风扇时，停止服务会将风扇设为最高档。风扇已经绑定内核温控时，页面提供状态查看。

配套 PMU 驱动提供 `fan_pwm_percent` 时，手动模式可设置 0–100% 的 PWM 占空比，步进为 1%。转速继续以实测 RPM 显示。原版驱动使用原来的档位控制。

## 副屏设置

- 亮度上限控制亮屏时的背光。最低亮度是变暗后的背光，设为 0 可熄屏。
- 分别设置电池和外接电源的亮屏时间，从最近一次唤醒或操作开始计时。页面「当前变暗计时」显示副屏实际使用的供电模式和时间。电池达到充电上限或暂停充电后，会继续用外接电源的设置，直至拔掉电源。
- 「移动唤醒」默认开启。取消勾选并保存后，移动设备不会唤醒副屏，也不会刷新亮屏计时。按键和 LuCI 翻页仍可唤醒。
- 可以调整短信页开关和数量，配置两组探测目标和协议，选择配色和预览当前画面。配色会保留现有布局。留空使用副屏原配置。

## 构建

将 `pcat-manager/`、`pcat2-display-mini/`、`luci-app-photonicat2/` 作为三个包目录加入 OpenWrt/ImmortalWrt 构建树。三个包共用仓库提交，在固件中只为光影猫二代提供。

若要启用 1% PWM 调速，在所用的 ImmortalWrt 固件源码根目录应用 `kernel/001-photonicat-pm-pwm-percent.patch`（`patch -p1`），并用该固件的内核一起构建 `kmod-photonicat-pm`。该模块需与设备运行的内核匹配。

GitHub Actions 使用 ImmortalWrt rockchip/armv8 SDK 构建 opkg 和 apk 包。手动运行时默认发布，标签由 `luci-app-photonicat2/Makefile` 的 `PKG_VERSION` 自动生成。取消勾选 `publish` 可只构建测试产物。推送与 `PKG_VERSION` 匹配的版本标签也会触发发布。
