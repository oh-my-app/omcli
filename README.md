# omcli

`omcli` 将多个 macOS 小工具合并到一个命令中：

```sh
omcli lockscreen
omcli lockscreen status
omcli ncdu
omcli ncdu dump
omcli ncdu read
omcli ncdu list
omcli ncdu prune
omcli sidecar
omcli sidecar connect
omcli sidecar disconnect
omcli iphone ssh
omcli codex recover
omcli sentry status
omcli update
```

不带参数运行 `omcli` 显示帮助。运行 `omcli update --help` 查看更新选项。
项目仅支持运行 macOS 的 Apple Silicon（`arm64`）设备。

## 安装

在 Apple Silicon、macOS 26 或更高版本上，用有权写入 `/Applications` 的普通账户
运行 miniTools 的[安装脚本](https://raw.githubusercontent.com/oh-my-brew/miniTools/master/install.sh)，
无需 `sudo`。脚本安装 miniTools，并将 `~/.local/bin/omcli` 链接到应用内的
Swift 启动器 `/Applications/miniTools.app/Contents/Helpers/omcli`。

如果旧版 miniTools 仍由 Homebrew Cask 管理，请先按 miniTools 的迁移说明处理。
如果 `~/.local/bin/omcli` 已被其他文件或链接占用，脚本会停止并保留原文件。
请确认其用途后再手动移开。

```sh
curl -fsSL https://raw.githubusercontent.com/oh-my-brew/miniTools/master/install.sh | /bin/bash
```

在终端中检查命令路径和产品版本。

```sh
export PATH="$HOME/.local/bin:$PATH"
command -v omcli
omcli --version
```

`command -v omcli` 应显示 `$HOME/.local/bin/omcli` 展开后的路径。若仍命中旧的
Homebrew 入口或其他同名命令，用 `type -a omcli` 排查。按需将上面的 `export`
加入 shell 启动文件，确保新终端也优先使用 `~/.local/bin`。

启动器复用 `~/.local/share/omcli/current` 指向的有效版本。没有可用缓存时，
首次运行需要联网下载并校验稳定版。之后直接运行缓存中的 Go 单文件程序。
`omcli --version` 显示该程序的版本。后续用 `omcli update` [更新 omcli](#自更新)，
启动器随 miniTools 更新。迁移时无需清空缓存、Sentry 配置或 ncdu 快照。

## 命令

### 锁屏

```sh
omcli lockscreen
omcli lockscreen --method agent
omcli lockscreen status
omcli lockscreen doctor
```

- `omcli lockscreen` 使用 `auto`：图形会话先尝试 `direct`，后台或 SSH 会话先
  尝试临时 GUI `agent`；未确认锁屏时，仅在密码延迟为“立即”时回退到
  `display-sleep`。每种方法都会在 3 秒内回读系统锁屏标志，只有确认已锁屏才成功。
- `omcli lockscreen --method METHOD` 显式选择 `auto`、`direct`、`agent`、
  `display-sleep` 或 `hotkey`。`hotkey` 使用原生 CoreGraphics 发送 Apple 官方的
  Control-Command-Q，仅显式调用，不进入 `auto`，且需要辅助功能权限。
- `omcli lockscreen status` 只读当前状态，输出 `locked` 或 `unlocked`。
- `omcli lockscreen doctor` 只读当前会话、控制台用户、GUI agent、密码延迟和
  各原生方法的能力信息，不弹出权限请求。`gui_domain=available` 只表示图形会话
  存在；是否允许临时载入 agent 仍以真正调用结果为准。
- 退出码：`0` 已锁屏，`1` 未锁屏，`2` 参数错误，`3` 无法读取锁屏状态或没有
  可用的锁定机制。`omcli lockscreen` 不再无条件返回成功。

`direct` 在运行时用 `dlopen` 解析 Apple 私有 `login` 框架中的
`SACLockScreenImmediate`，因此不静态链接私有框架。`agent` 临时将同一动作加载到
当前控制台用户的 GUI launchd domain，完成或超时后立即 bootout 并删除临时文件；
异常遗留会在下次调用时恢复。`display-sleep` 使用 `pmset displaysleepnow`，并先
确认系统配置为显示器关闭后立即要求密码。所有系统调用返回后仍须观察到
`IOConsoleLocked` 才算成功。

### ncdu 快照

- `ncdu` 是可选依赖。只有扫描或打开快照时才需要，缺少时会提示 `brew install ncdu` 并退出。omcli 不自动安装。
- `omcli ncdu` 和 `omcli ncdu help` 只显示帮助，不扫描磁盘。
- `omcli ncdu dump [DIRECTORY]` 扫描指定目录；省略目录时扫描启动卷。只有扫描
  `/` 时才排除 `System`、`Volumes` 和 `~/.Trash`。线程数取自当前设备的
  `sysctl hw.logicalcpu`，不使用固定或过量线程数。
- 快照按规范化目标路径分组，存放在
  `${XDG_STATE_HOME:-$HOME/.local/state}/omcli/ncdu/<名称>-<路径哈希>/`，文件名为
  `YYYYMMDD-HHMMSS-NNN.ncdu`。目标目录权限为 `700`，快照使用私有 umask；扫描先
  写同目录临时文件，成功后再原子重命名。
- `omcli ncdu read` 打开所有目标中最新的快照；传入目录时打开该目标的最新快照；
  传入普通文件时打开明确指定的快照。
- `omcli ncdu list` 按创建时间倒序列出受管快照的时间、大小、目标和完整路径。
- `omcli ncdu prune` 每个扫描目标分别保留最近3份；`--keep N` 修改保留数量，
  `--dry-run` 只预览。它只处理符合受管命名规则的快照，不处理其他文件。

示例：

```sh
omcli ncdu dump
omcli ncdu dump ~/Code
omcli ncdu read
omcli ncdu read ~/Code
omcli ncdu list
omcli ncdu prune --dry-run
omcli ncdu prune --keep 10
```

`dump` 会输出规范化后的扫描目标、快照路径和耗时。同一秒生成多份时递增 `NNN`。
旧的 `~/.ncdu.<时间戳>` 不会被读取、列出、迁移或清理。

### 随航（Sidecar）

```sh
omcli sidecar list
omcli sidecar connect [DEVICE]
omcli sidecar disconnect [DEVICE]
```

- `omcli sidecar` 和 `omcli sidecar help` 只显示帮助，不改变显示器连接。
- `list` 列出当前可发现的随航设备。
- `connect DEVICE` 连接指定 iPad；省略名称时，只有一台可发现设备才会自动选择。
- `disconnect DEVICE` 断开指定 iPad；省略名称时，只有一台已连接设备会自动选择。
- 没有已连接设备时，无参数 `disconnect` 直接成功退出。
- 发现或连接多台设备时必须明确提供名称；omcli 不承诺 macOS 支持同时使用
  多台 iPad 作为随航显示器。

该功能使用 Apple 未公开的 `SidecarCore` 私有框架，不需要通过辅助功能权限点击
控制中心，但可能在 macOS 升级后失效。Mac 与 iPad 仍须满足 Apple 的随航要求，
包括使用同一 Apple 账户；无线连接还要求开启蓝牙、Wi-Fi 和接力。iPad 锁定或
休眠时可能可被发现但无法连接。

### iPhone USB SSH

只有 `omcli iphone ssh` 需要 `iproxy` 和 `ssh`。如果 `PATH` 中找不到 `iproxy`，
可用 `brew install libusbmuxd` 安装。omcli 不会自动安装依赖。

```sh
omcli iphone ssh
omcli iphone ssh uname -a
```

`omcli iphone ssh` 使用 `iproxy` 临时建立 `localhost:2222 -> iPhone:22`
的 USB 转发，然后通过现有的 `iphone.jb` SSH 配置连接设备。SSH 退出或命令被
中断时，只终止本次启动的 `iproxy` 并删除临时日志，不安装或启动常驻服务。

本地端口 2222 已被占用、没有连接设备、`iproxy` 提前退出或三秒内没有建立
转发时，命令会失败并保留原有进程。用户名、密钥及其他 SSH 选项继续由
`~/.ssh/config` 中的 `iphone.jb` 管理。

### active writer 应急恢复

```sh
omcli codex recover
```

`omcli codex` 和 `omcli codex help` 只显示帮助。`recover` 查找所有正在持有
`~/.codex/thread-writer-locks` 中文件的进程，去重后
向它们发送 `SIGTERM`。没有持有进程时直接成功退出，不发送信号。

这是明确出现 `active writer` 或会话占用时的人工应急命令，可能终止 ChatGPT
Desktop、Codex 或正在生成的响应，不应自动执行，也不能代替正确的多设备连接
方式。

## 开发

使用 Go 1.27.5、Make 和 Python 3。锁屏与随航在同一个 Go 程序的独立子进程中运行，
通过 purego v0.11.3 动态访问系统框架。发行目标为 Apple Silicon，无需 cgo 或 macOS SDK。

```sh
sh tests/test.sh
make build
```

`make test` 与 `sh tests/test.sh` 等价。测试使用临时 HOME、替身命令和模拟传输，
覆盖命令行、更新、Sentry 与原生调用边界。`make build-cli` 生成当前主机可执行的 CLI。
`make build` 交叉生成唯一的 macOS arm64 程序 `bin/omcli`。Linux 验证 Mach-O
结构和更新流程，无法运行 macOS 原生接口。

## 发布

开发完成后从固定源码提交请求独立候选，构建与质量检查并行。Beta 包就绪后即可安装体验；
必需检查通过后自动将同一 tar.gz 和 SHA-256 提升为正式 Release，不等待人工批准、不重新打包。
过期候选不能提升。Release 包含预编译的 arm64 程序，安装时无需本地编译。

发行入口、候选身份、重试和启动器分工见 [RELEASING.md](RELEASING.md)。
文档维护不自动发版；真实系统行为仍由用户体验确认。

## 自更新

`omcli update help` 和 `omcli update --help` 显示所有选项。新版本只解析 `yyMMdd.x`
格式。稳定版标签为 `v<版本>`，Beta 为 `v<版本>-beta.<run-id>`。

`omcli update --check` 只检查稳定版。`omcli update` 核对下载文件名、SHA-256、归档路径、
唯一可执行文件和版本后，原子切换 `~/.local/share/omcli/current` 相对链接。
链接指向 `releases/<完整标签去掉开头的 v>`，其中 `.release-tag` 保存带 `v` 的完整标签，
`VERSION` 保存不含 Beta 后缀的版本，`bin/` 仅有 `omcli`。下载或校验失败时仍使用原版本。

`omcli update --beta` 安装最新的 prerelease 候选，`omcli update --check-beta` 只检查。候选 tag
单独记录，同版本的不同候选仍能切换。已在目标标签时不重复下载。正式版发布后，
普通 `omcli update` 会把同版本 Beta 切回稳定通道。

更新保留当前和前一个版本。从 Beta 切换到同版本稳定版时，该 Beta 也会作为前一个版本保留。
`omcli update --reset` 清除用户级版本和 `current` 链接，保留配置及快照。
更新和重置都不会改写 `~/.local/bin/omcli` 或 miniTools 应用。
下次通过启动器运行会重新下载稳定版。直接执行独立二进制时可用 `OMCLI_USE_BUNDLED=1`
禁止该进程委派给用户级版本。

## 可选错误上报

默认关闭。`omcli sentry status` 只在本地检查配置，不联网，也不显示 DSN、主机或文件路径。
没有配置时显示 `no_dsn`。omcli 不会自行创建配置或下载凭据。

要在个人设备上长期启用，用密钥管理器将 omcli 项目的单行 HTTPS 公共 DSN 写到
`~/.config/omcli/sentry.dsn`。`omcli` 目录权限须为 `700`，文件权限须为 `600` 或 `400`，
两者都须归当前用户所有。默认路径下的 `.config`、`omcli` 和文件都不能是符号链接。
不同 shell 和非交互进程只需有相同的绝对路径 `HOME`，无需设置启动文件。不要将 DSN
放入命令行、日志或仓库。

优先级从高到低为 `OMCLI_SENTRY_DISABLED=1`、非空 `SENTRY_DSN`、非空
`OMCLI_SENTRY_DSN_FILE`、默认文件。显式文件须使用绝对路径，遵守同样的文件权限、
归属和非符号链接要求。选中的配置无效时停止上报。可以用以下命令检查和临时停用。

```sh
omcli sentry status
OMCLI_SENTRY_DISABLED=1 omcli sentry status
```

`disabled` 表示强制停用，`unsafe_or_unreadable_file` 表示需检查文件归属、权限和绝对路径。
`ready source=default_file` 表示发现了有效的默认文件。长期停用时将默认文件移出该路径，
停止额外的 DSN 注入，并在当前终端执行 `unset OMCLI_SENTRY_DSN_FILE SENTRY_DSN`。
升级不会写入这些配置。

用户级委托只执行一次。版本探测、委托和外部工具均不继承 `SENTRY_DSN` 或
`SENTRY_AUTH_TOKEN`。委托时若设置了单次 `SENTRY_DSN`，该次上报会停用，避免改用
其他配置。跨版本长期启用请用私有文件。需要单次注入时可直接运行目标版本的程序。

只在锁屏、ncdu 扫描、随航连接或断开、Codex 恢复、稳定版或 Beta 安装失败时尝试上报。
成功、帮助、参数校验、查询、设备选择、用户中断和 iPhone SSH 不上报。事件只使用固定
操作名、退出码、耗时（整秒）、版本、环境和事件元数据。原始报错、参数、设备名、路径、
请求内容和环境变量列表都不发送。旧的 `OMCLI_SENTRY_CAPTURE_USER_ERRORS` 不再放开采集。

`SENTRY_ENVIRONMENT` 默认 `production`，也支持 `staging`、`development`、`test` 和
`sentry-smoke`。`SENTRY_RELEASE` 默认 `omcli@<当前版本>`，覆盖值须沿用同一版本格式。
`OMCLI_SENTRY_SAMPLE_RATE` 为 0 到 1 的小数，默认 `1.0`，设为 0 时显示 `sampled_out`。
`OMCLI_SENTRY_TIMEOUT_SECONDS` 接受 1 到 5 的整数，默认 2 秒。配置无效或发送失败时，
原命令输出和退出码保持不变。

需要验证投递时，显式运行 `omcli sentry test`。它绕过日常采样，仍遵守停用开关，
仅发送一条 `sentry_test=true` 的合成错误，环境固定为 `sentry-smoke`，版本取当前程序。
返回的 `event_id` 可用于在 Sentry 中核对是否入库。生产告警应限定 `production` 并排除
`sentry_test=true`，全环境通知需另外配置。开发者可运行 `scripts/sentry-smoke.sh`
重建并测试仓库里的 CLI。两种测试都不会执行设备操作。

## 许可证

omcli 集成代码、iPhone USB 命令和 `codex` 使用 [MIT License](LICENSE)。随航模块基于
[SidecarLauncher](https://github.com/Ocasio-J/SidecarLauncher) 修改，其 MIT
许可证见 [LICENSE-SIDECARLAUNCHER](LICENSE-SIDECARLAUNCHER)。从
`omzcj/dotfiles` 迁移的 ncdu 封装，以及从 `omzcj/lockscreen` 迁移的锁屏
模块，继续使用 [Apache License 2.0](LICENSE-APACHE)；组件说明见
[NOTICE](NOTICE)。purego 使用 Apache 2.0，Go 运行时的 BSD 许可见 [LICENSE-GO](LICENSE-GO)。

## 维护入口

助手开发与验证边界见 [AGENTS.md](AGENTS.md)，发行与回执协议见
[RELEASING.md](RELEASING.md)。项目具体决定跟随这些仓库文档维护，
交接说明实际提交、检查与未完成项，不依赖其他项目会话的历史上下文。
