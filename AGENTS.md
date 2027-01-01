# omcli 工程约定

本文件适用于整个仓库。`README.md` 面向用户，`RELEASING.md` 记录产品发行流程；这里保存开发、验证和委派边界。

## 开发

- 开始前检查 Git 状态，保留用户与其他会话的修改；不要 reset、clean、stash、强推或擅自切换分支。
- 源码修改应补充隔离的自动化测试并同步用户文档。`sh tests/test.sh` 在主机运行 Go 测试和隔离黑盒回归。`make build` 交叉生成唯一的 Darwin arm64 程序 `bin/omcli`，原生子进程复用同一个文件。
- PR、主线和候选检查均在 Linux 运行。按 `RELEASING.md` 用固定的 release-ci 验证单文件包、Mach-O 和隔离更新。macOS 原生只读检查可手动补充，不是发行门禁。
- 不在本地测试真实功能，不把开发产物安装到 Homebrew prefix。不得执行锁屏、磁盘扫描或清理、Sidecar 连接、iPhone SSH、Codex writer 恢复等有副作用的命令。
- 自动化检查通过不等于功能已经人工验证；交付时明确列出未做的运行时验证。

## 发行边界

- 开发任务需要发行时，按 `RELEASING.md` 从准确源码请求Actions独立候选；Beta构建与质量检查并行，通过后自动提升原制品。
- 详细入口、状态与失败恢复只维护在发行文档；不再依赖发布代理或人工批准。
- 保留候选/tree/摘要一致性、不可变制品、最新候选保护及必要分支检查；不覆盖标签、Release或绕过失败。
- 产品Release不等待Tap、不安装设备、不发送飞书通知。文档修订不自动触发发行。

## 文档与接续

- 用户使用说明放 `README.md`，开发约定放本文件，发行决定与回执协议只在 `RELEASING.md` 维护；不复制 Amadeus 的个人资料或其他项目上下文。
- 开始或接续发行先核对 Actions run、release-state、候选 PR 和远端实际状态；普通开发只读取当前任务需要的内容。
- 单纯文档维护不自动启动 Beta/Promote；提交和推送遵循当前任务授权，不创建版本 tag、不调整 `VERSION`。
- 交接注明准确提交、实际检查、未验证项、阻塞及具体下一步；不要将推送成功等同于发行或真实功能验收。

## 提交、合入和恢复

- 从最新 `main` 开短分支，提交前核对差异。通过 PR 核对准确 head 的必需检查，解决讨论后 squash 合入，再核对合入提交的主线检查。交接附提交、运行和未验证项。
- 发布需另有授权。只对准确 SHA 请求一次，新提交重新授权。失败先核对原 run、`release-state`、候选 PR、标签和制品摘要，确认可重试后再恢复原 run。不要重复分配版本或覆盖制品。

## Issue 与验收

简单修改可直接提 PR。跨次跟进、待决策或需要实际体验的任务先开 Bug、Feature 或 Task，写清验收条件，关联组织私有 Project。公开内容必须脱敏。
优先级用 `priority:P0`、`priority:P1` 或 `priority:P2`，依赖决策、受阻或待体验时分别加 `needs:decision`、`blocked` 或 `needs:verification`。
需要体验时用 `Refs #编号` 关联 PR，保留 Issue 到验收通过再关闭。自动化通过只说明已完成对应检查。
`release` 只用于已明确授权的准确提交，分流 Issue 或普通 PR 时禁用该标签。
