# omcli 自动候选与正式发行

## CodeQL 合入检查

`CodeQL security` 要求日常扫描矩阵全部通过。每种语言核对当次 SARIF 报告，缺少结果或发现安全分数达到 7.0 的问题时阻止合入，既有高危问题也计入。候选独立扫描，隔离作业只向准确候选 SHA 回写结果。非日常语言和已停用的旧配置不参与合入判定。更新共享检查时核对所有调用点的完整 SHA。

## 自动发行（2026-10-25 用户决定）

`Publish Beta and Stable Release`（`beta.yml`）会在检查通过后自动正式发布。普通 PR 合入只触发主线检查。

只有 writer 对同仓、面向 `main` 的非草稿开发 PR 明确添加 `release` 标签时才授权当次 head。
后续推送或草稿转就绪不会继承授权，需要移除并重新添加标签。`beta.yml` 只监听 `pull_request_target` 的 `labeled` 事件和手动精确 SHA。
准备阶段仅运行固定的共享脚本，复核主线、发起人、分支、唯一开放 PR、标签和准确提交。
撤标、撤权或变更 head 会使旧候选失效。仅 `cmd/`、`internal/` 下常规 Go 源文件和根目录、`docs/` 的 Markdown 可直接请求。
依赖、脚本、工作流和其他受保护输入需先合入主线，再按主线 SHA 派发。两个入口每次只用一个。

也可以由仓库 writer 从 `main` 对本仓库分支的准确 head 手动派发。

```sh
gh workflow run beta.yml --ref main --field source_ref=<40位准确源码SHA>
```

- 默认分支 workflow 固定 release-ci `a8ff019d899f331c130fa1fde4ecb16e7e62f575`，设置 `VERSION_SCHEME=compact`。协调脚本创建独立 `release/auto-<run-id>` 分支与候选 PR，不回写开发分支或本地工作树。`yyMMdd.x` 的日期取上海时间，序号从 1 开始，在本仓跨日递增，不补零。`release-state` 的 `.compact-reservation.json` 保存预留记录，中断后重试原 run，已预留的序号不可重新分配。
- `VERSION`、`omcli --version`、压缩包及 Sentry release 使用同一短版本。Beta 标签为 `v<版本>-beta.<run-id>`，正式标签为 `v<版本>`。历史标签不变。
- 包构建与单元/回归测试、CodeQL 快速语言扫描并行。Beta 只等包和必要分发验证，不等质量测试；Beta 可在安装体验前因 CI 已通过而自动提升。
- Beta、manifest、SHA 不可覆盖。重试已存在的 Beta 时下载原制品，不重新构建。失败保留候选与 CI 证据；修复后创建新版本，旧版本不覆盖。
- `release-state` 分支保留最新候选与版本预留。准备候选、移动 Beta feed、正式提升共用 publication concurrency；构建/测试不持有发布锁。发布前核对候选身份及开发 PR 最新 head，已取代候选不得写 feed 或正式版。
- 自动测试报告到准确候选 SHA，保留原有严格分支保护。CI 成功后以 squash 合入候选 PR，要求合入 tree 与已测试候选 tree 完全一致；有冲突或并发基线变化时停止，不绕过保护，不把不同源码当作同一候选。
- 正式版从 GitHub 下载 Beta 原制品，验证 manifest 和 SHA，然后发布相同字节；不重新构建、签名或公证。正式标签指向同 tree 的合入 commit，manifest 保留 source/candidate 身份。
- 不要求 Git 标签签名，不为此维护额外密钥；正式标签仍不可覆盖，指向受保护合入且 tree 与候选一致的 commit。应用签名、公证及更新签名不受此简化影响。
- 不再需要发布 subagent、`release-approved` 标签、人工复制候选 SHA 批准或单独 Promote 派发。失败任务可从同一 Actions run 重跑；新源码使用新请求。产品 Release 独立完成，不更新 Tap、不升级设备、不发送飞书通知。

## 正式合入验收

`release-state` 禁止删除和强推，协调器仍可追加预留和发行记录。正式提升和生产 Sentry 步骤成功后，
同一发布锁内复核候选测试与 CodeQL 状态、已合入 PR、Git tree、两个标签和制品摘要。
最终合入提交的 `Release verification` 状态链接到原发行 run，摘要列出候选、正式提交和下载地址。
这一步复用已检查的制品，无需重新构建。检查通过后仅删除仍指向原候选的 `release/auto-<run-id>`。
分支已删除可安全重试。若分支移动、证据缺失或出现更新的预留，保留现场并核查原 run，勿重新派发。

## 构建与安装

`CI`（`tests.yml`）在开发 PR 和每次普通 `main` 推送上运行。`test` 在 Ubuntu 执行 `sh tests/test.sh`、工作流回归、交叉打包及原包复验。
主线 CodeQL 和发行候选也只用 Linux。发行重新检出准确候选，不采用开发 PR 的状态或制品。

Ubuntu 使用 Go 1.27.5 和 `CGO_ENABLED=0` 构建一次 Darwin arm64 单文件。
`python3 -I tests/package.py build` 用固定的 release-ci 打包两次并比对字节，校验
manifest、摘要、Mach-O 和 Go 构建信息，使用真实归档及校验文件运行隔离更新回归。
本地将 `RELEASE_CI` 指向固定提交的检出目录。`RELEASE_POLICY` 限定 `bin/omcli` 单文件，
PR 与发行工作流显式设置，覆盖构建、重试、Beta 和正式提升。资产为
`omcli-<版本>.tar.gz` 和同名 `.tar.gz.sha256`。包根为 `omcli-<版本>/`，
包含 `VERSION`、许可和文档，`bin/` 仅允许一个非空、可执行的普通文件 `omcli`。
Beta 按准确 artifact ID 取包。已有 Beta 走 `reuse`，不再编译产品。
如需补充验证，可在匹配源码的 Mac 上对同一份 `dist/` 手动运行
`python3 -I tests/package.py native` 检查签名、版本、离线 Sentry 和原生只读入口。
该检查不参与自动发行。

Ubuntu 另行执行隔离回归和 CodeQL Actions、Go 扫描，Go 分析目标包含 Darwin 文件。
只有 Linux 测试、打包和安全扫描全部通过，独立状态任务才将 `test`
回写为成功并允许正式提升。仅协调脚本生成的候选版本提交使用 `[skip ci]`，避免机器人
创建 PR 时重复请求审批。检查候选时以发行 run 和候选 SHA 的 `test` 状态为准。
若 GitHub 仍产生待审批检查，核对保护规则和实际状态，不绕过检查。
`omcli update --beta` 安装最新候选，`omcli update` 使用稳定版本。

### miniTools 启动器与产品更新

用户通过 miniTools 根目录的 [install.sh](https://raw.githubusercontent.com/oh-my-app/miniTools/main/install.sh)
安装 `/Applications/miniTools.app` 及 `~/.local/bin/omcli` 链接。Swift 启动器由
miniTools 随包分发。本仓只发布 Go 单文件产品，不打包启动器，不通过 Homebrew 分发。
发行验证使用隔离目录，不向应用包、用户命令目录或 Homebrew prefix 安装制品。

启动器和 Go 更新器共用[用户缓存](README.md#自更新)。`~/.local/share/omcli/current`
是指向 `releases/<完整标签去掉开头的 v>` 的相对链接。安装时写入 `.release-tag`
保存完整标签，`VERSION` 只含短版本号，`bin/omcli` 是唯一可执行入口。
启动器应直接执行该文件，避免通过 `PATH` 再次调用自身。切换稳定版、Beta 或重置
只操作用户缓存，保留应用和命令链接。重置后由启动器再次引导稳定版。

## 验收

记录 source/candidate/merged commit、对应 tree、PR、Actions run、Beta/正式标签和资产 SHA。
验证 Beta 发布不依赖质量 job、质量失败不能发布正式版、旧候选不能发布、原制品同 SHA，
以及重试不覆盖发布内容。配置 `SENTRY_AUTH_TOKEN` 时，Beta 还应在 Sentry 中看到
`omcli@<版本>` 的候选提交关联和 `staging` deploy，正式提升后看到同一 release 的
`production` deploy。自动化检查不等于锁屏、Sidecar 等真实功能已人工验证。

## Sentry 发布核对

`beta.yml` 在两个发布任务各自的 `product-publication` 锁内调用固定版本的
`release-ci/scripts/sentry_release.py`。只向此步骤注入 `SENTRY_AUTH_TOKEN`，缺少时跳过。
`staging` 校验 Beta tag 与候选 SHA，`production` 校验正式 tag、候选 PR 的合入 SHA、
`release-state` 和已测 tree。核对 `omcli@<版本>` 的 `ref`、`lastCommit` 和仓库名，
不要用 workflow 启动时的 `main` 代替正式提交。重跑时按 release 和环境复用 deploy。

首次采用新 workflow 时先让变更进入默认分支，再从更新后的 `main` 派发。
派发前检查排队任务和 `release-state`，同一源码只请求一次。候选 PR 的 `test`
状态由发行 run 回写到候选 SHA，另行核对该 run 中两项 CodeQL 和制品摘要。
若 Sentry 步骤失败，先查 GitHub 已发布内容，再重试原 run，勿重复分配版本。
