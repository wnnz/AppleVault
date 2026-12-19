# 果仓助手 (AppleVault)

> 项目开源地址：[https://github.com/wnnz/AppleVault](https://github.com/wnnz/AppleVault)

**果仓助手 (AppleVault)** 是一款支持 **Windows 与 macOS** 的现代化 Apple App Store 正版应用与历史版本下载管理工具，界面清新简约，支持将正版应用包直接安装至 iPhone / iPad 设备。

---

## 🌟 核心特色

- **🍎 官方正版授权**：使用您自己的 Apple ID 直接从苹果官方 App Store 下载，自带个人官方授权凭据，装入设备稳定不闪退。
- **📜 历史版本自由回退**：支持任意输入应用标识（Bundle ID）查询过往发布的全部历史版本，支持按版本号精确查找并一键下载。
- **📲 真机直连安装**：连接 USB 数据线即可自动识别设备规格与系统版本，安装前自动检查 IPA 完整性、签名结构、最低系统要求和设备类型兼容性。
- **👥 多账号灵活切换**：支持多 Apple ID 登录与一键无缝切换，支持按账号独立管理、清理凭据，并具备本地钥匙串密码保护。
- **✅ 可靠下载校验**：支持安全断点续传，并通过下载哈希与 ZIP CRC 校验避免使用损坏的 IPA。
- **🔄 自动检查更新**：启动时每日检查一次 GitHub Releases，也可在“关于软件”中一键手动检查最新发布版本。
- **📁 账号隔离归档**：下载的 IPA 安装包会自动按当前登录的 Apple ID 独立建立文件夹归档（Windows 位于 `data/downloads/账号标识/`，macOS 位于 `~/Library/Application Support/AppleVault/downloads/账号标识/`），井井有条。
- **🎨 纸间手绘与现代极简双风格**：采用同源实心九宫格手绘美学与现代 Apple 极简两种设计风格，支持自由切换，侧边栏导航开阔自然。
- **⚡ 轻量易用**：Windows 提供纯净免安装绿色便携包（不写注册表）；macOS 提供 Apple Silicon / Intel 通用（Universal）`.dmg` 与 `.zip` 应用包。

---

## 📸 界面预览

### 1. 应用搜索
输入应用名称或关键词即可实时检索 App Store，支持快速查看版本、价格并直接加入下载。
![应用搜索](docs/images/01_search.png)

---

### 2. 历史版本检索
输入目标应用的 Bundle ID 即可获取完整的历史版本发布记录，支持根据具体版本号快速定位查找。
![历史版本](docs/images/02_versions.png)

---

### 3. 下载中心
直观的任务卡片展示，实时查看下载进度、下载速度、文件体积与任务状态，支持多任务并行与出错重试。
![下载中心](docs/images/03_download.png)

---

### 4. 已购应用库
轻松浏览当前 Apple ID 名下已获得正版许可的全部应用，方便快速重新获取与下载。
![已购应用](docs/images/04_purchased.png)

---

### 5. 设备直装
通过 USB 数据线直连 iOS 设备，支持拖放 IPA 安装包，自动完成 IPA 完整性、签名结构、最低系统版本与设备类型兼容性检测，一键安全传输安装。
![设备直装](docs/images/05_installer.png)

---

### 6. 账号中心
安全便捷的 Apple ID 登录管理，支持多账号列表展示与一键无缝切换，提供按账号独立清理凭据、刷新状态，并具备本地钥匙串密码保护与双重认证（2FA）秒级确认。
![账号中心](docs/images/06_account.png)

---

### 7. 系统设置
统一规整的参数配置面板，支持配置网络代理以改善国内访问、自定义默认下载平台与一键打开保存目录。
![系统设置](docs/images/07_settings.png)

---

### 8. 关于软件
包含软件版本、检查更新、开源信息以及官方 GitHub 仓库直达链接，支持启动时自动检查与一键手动检测新版本。
![关于软件](docs/images/08_about.png)

---

## 🚀 快速上手

### 运行环境要求
- **Windows**：Windows 10 / Windows 11（64 位）；需安装 Apple 设备通信驱动（可通过安装官方 iTunes 或 Apple Devices 获得）
- **macOS**：macOS 11 及以上（Apple Silicon 与 Intel 通用 Universal 应用包），系统原生支持 iOS 设备通信
- **网络条件**：若连接 Apple App Store 接口较慢，可在「系统设置」中开启本地网络代理

### 使用步骤
1. **安装与启动**：
   - **Windows**：下载发布压缩包后解压到任意文件夹，双击运行 `AppleVault.exe`。
   - **macOS**：下载 `.dmg`（或 `.zip`）后将 `AppleVault.app` 拖入「应用程序（Applications）」文件夹打开。若 macOS 提示“AppleVault 已损坏”或“无法验证开发者”（未经过 Apple 公证），请在终端执行以下命令后重新打开：
     ```bash
     sudo xattr -cr /Applications/AppleVault.app
     ```
2. **登录账号**：在「账号中心」输入您的 Apple ID 邮箱与密码；若开启了双重认证，在手机弹出的提示中确认后输入 6 位验证码即可完成登录。
3. **搜索并下载**：在「应用搜索」中找到心仪的应用，或在「历史版本」中找到指定的历史版本，点击下载。
4. **安装到设备**：
   - 使用 USB 数据线将 iPhone / iPad 连接至电脑；
   - **点亮设备屏幕并输入密码解锁**，若弹出提示请点击「信任此电脑」；
   - 在「设备直装」页面中选择下载好的应用包及已识别的目标设备，点击「开始安装到设备」即可完成装机。

---

## 📂 源码目录结构

```text
AppleVault/
├── src/                     # 应用源码
│   ├── main.go              # Wails 应用入口
│   ├── backend/             # Go 后端实现与测试
│   └── frontend/            # Vue 前端源码及 Wails 绑定
├── scripts/                 # Windows / macOS 打包与版本同步脚本
├── tools/                   # 设备管理所需的外部工具
├── build/                   # Wails 资源与发布产物
├── docs/                    # 项目文档和截图
├── third_party/             # 第三方许可证
├── build_release.ps1        # Windows 发布构建脚本
├── go.mod
└── wails.json
```

---

## 📂 数据目录结构

- **Windows（纯净免安装便携模式）**：所有数据和依赖均存放在程序同级目录下：
  ```text
  AppleVault/
  ├── AppleVault.exe            # 软件主程序
  ├── tools/                    # 外部运行依赖工具
  │   └── ios.exe               # 苹果设备检测与安装支持
  └── data/                     # 运行时自动生成的全量数据目录
      ├── settings.json         # 软件偏好与代理配置
      ├── tasks.json            # 下载任务记录
      └── downloads/            # IPA 安装包下载保存目录（按账号自动归档）
          └── 您的AppleID/       # 对应账号专属下载目录
  ```
- **macOS**：内置工具打包于 `AppleVault.app/Contents/Resources/tools/ios`，运行数据默认存放在 `~/Library/Application Support/AppleVault/`。

---

## 📜 致谢与免责声明

- App Store 模块衍生自 MIT 许可的 [majd/ipatool](https://github.com/majd/ipatool)，已按 AppleVault 的调用方式移植为进程内 Go 实现；版权与许可证见 `third_party/ipatool-LICENSE.txt`。
- 苹果设备检测与安装功能由 MIT 许可的 [danielpaulus/go-ios](https://github.com/danielpaulus/go-ios) 提供支持；版权与许可证见 `third_party/go-ios-LICENSE.txt`。
- 本项目仅为第三方独立开源图形界面工具，所有应用包均来自 Apple 官方服务器，与 Apple Inc. 无任何官方隶属、赞助或合作关系。
- 使用本项目下载应用请遵守 Apple 开发者协议及相关法律法规，请勿用于商业传播或侵权用途。
