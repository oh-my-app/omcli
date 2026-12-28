# omcli 自动候选与正式发行

## 自动发行（2026-10-25 用户决定）

同仓库、目标为 `main` 的开发 PR 添加 `release` 标签后，在转为 ready 或后续源码更新时
也会自动请求候选。`release-request.yml` 只传递请求，不检出代码、不读取凭据。
默认分支的 `beta.yml` 通过 `workflow_run` 接收成功信号。受信协调脚本根据 GitHub
事件和实时 PR 核对发起人写权限、来源仓库、分支、准确 SHA、标签和非草稿状态。
不读取信号工作流的制品。重复请求当前源码不会再分配版本，撤销标签或更改 head
会阻止旧候选继续发布。普通 PR 的 Tests 和 CodeQL 保持独立。

也可以由仓库 writer 从 `main` 对本仓库分支的准确 head 手动派发。

```sh
gh workflow run beta.yml --ref main --field source_ref=<40位准确源码SHA>
```

- 受信任默认分支 workflow 调用固定 SHA 的 brew-ci 协调脚本，创建独立 `release/auto-<run-id>` 分支与候选 PR，不回写开发分支或本地工作树。以当前默认分支合入请求源码后分配新的 `YYYY.MM.DD.N`，候选 PR 指向准确 commit/tree。组织允许相关权限，只在这两个产品仓库启用 Actions 创建候选 PR。
- 包构建与单元/回归测试、CodeQL 快速语言扫描并行。Beta 只等包和必要分发验证，不等质量测试；Beta 可在安装体验前因 CI 已通过而自动提升。
- Beta、manifest、SHA 不可覆盖。重试已存在的 Beta 时下载原制品，不重新构建。失败保留候选与 CI 证据；修复后创建新版本，旧版本不覆盖。
- `release-state` 分支保留最新候选与版本预留。准备候选、移动 Beta feed、正式提升共用 publication concurrency；构建/测试不持有发布锁。发布前核对候选身份及开发 PR 最新 head，已取代候选不得写 feed 或正式版。
- 自动测试报告到准确候选 SHA，保留原有严格分支保护。CI 成功后以 squash 合入候选 PR，要求合入 tree 与已测试候选 tree 完全一致；有冲突或并发基线变化时停止，不绕过保护，不把不同源码当作同一候选。
- 正式版从 GitHub 下载 Beta 原制品，验证 manifest 和 SHA，然后发布相同字节；不重新构建、签名或公证。正式标签指向同 tree 的合入 commit，manifest 保留 source/candidate 身份。
- 不要求 Git 标签签名，不为此维护额外密钥；正式标签仍不可覆盖，指向受保护合入且 tree 与候选一致的 commit。应用签名、公证及更新签名不受此简化影响。
- 不再需要发布 subagent、`release-approved` 标签、人工复制候选 SHA 批准或单独 Promote 派发。失败任务可从同一 Actions run 重跑；新源码使用新请求。产品 Release 完成不等待 Tap，不升级设备，不发送飞书通知。

## 构建与安装

开发 PR 在 Ubuntu 上执行可移植测试，更新同一 PR 会取消旧的 Tests 运行。只有同仓库 PR
的合并提交与事件双方 SHA 相符，且只修改根目录 README.md、AGENTS.md 或 RELEASING.md
时才省去 macOS。其他情况（包括 fork 或无法确认差异）运行 macOS 构建和平台测试。
独立的 `test` 汇总任务要求 Linux 成功，并检查 Mac 结果或明确的纯文档证据。
CodeQL 仍在 PR 和主线独立运行。发行不使用开发 PR 的状态或制品作为通过依据。

每个发行候选只分配一个 macOS 构建任务。新包执行一次 `make -j3 build`，两次归档
比较字节，再校验 manifest、摘要和包内三个可执行文件。重试已有 Beta 时下载原包
并执行相同校验。`OMCLI_PLATFORM_ONLY=1 sh tests/test.sh` 在 Mac 上检查包内程序、
原生 helper 和模拟更新，覆盖 BSD 工具和 Sentry。上传后按本次任务返回的制品 ID 取包。
Beta 等待这部分分发验证，无需等待并行的 Ubuntu 回归测试或 CodeQL。

Ubuntu 从准确候选 SHA 执行 `make build-cli` 与 `OMCLI_PORTABLE_ONLY=1 sh tests/test.sh`，
CodeQL 分析 Actions 和 C/C++。只有两者及 macOS 打包验证全部成功，独立状态任务才将 `test`
回写为成功并允许正式提升。仅协调脚本生成的候选版本提交使用 `[skip ci]`，避免机器人
创建 PR 时重复请求审批。检查候选时以发行 run 和候选 SHA 的 `test` 状态为准。
若 GitHub 仍产生待审批检查，核对保护规则和实际状态，不绕过检查。
`omcli update --beta` 安装最新候选，`omcli update` 使用稳定版本。
Homebrew Cellar 保持只读；不得把构建包安装到本机 prefix 作为发行验证。

## 验收

记录 source/candidate/merged commit、对应 tree、PR、Actions run、Beta/正式标签和资产 SHA。
验证 Beta 发布不依赖质量 job、质量失败不能发布正式版、旧候选不能发布、原制品同 SHA，
以及重试不覆盖发布内容。配置 `SENTRY_AUTH_TOKEN` 时，Beta 还应在 Sentry 中看到
`omcli@<版本>` 的候选提交关联和 `staging` deploy，正式提升后看到同一 release 的
`production` deploy。自动化检查不等于锁屏、Sidecar 等真实功能已人工验证。

## Sentry 发布核对

`beta.yml` 在两个发布任务各自的 `product-publication` 锁内调用固定版本的
`brew-ci/scripts/sentry_release.py`。只向此步骤注入 `SENTRY_AUTH_TOKEN`，缺少时跳过。
`staging` 校验 Beta tag 与候选 SHA，`production` 校验正式 tag、候选 PR 的合入 SHA、
`release-state` 和已测 tree。核对 `omcli@<版本>` 的 `ref`、`lastCommit` 和仓库名，
不要用 workflow 启动时的 `main` 代替正式提交。重跑时按 release 和环境复用 deploy。

首次采用新 workflow 时先让变更进入默认分支，再从更新后的 `main` 派发。
派发前检查排队任务和 `release-state`，同一源码只请求一次。候选 PR 的 `test`
状态由发行 run 回写到候选 SHA，另行核对该 run 中两项 CodeQL 和制品摘要。
若 Sentry 步骤失败，先查 GitHub 已发布内容，再重试原 run，勿重复分配版本。
