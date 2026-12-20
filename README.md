# GoECS Web

[需求文档](docs/需求文档.md) · [设计文档](docs/设计文档.md)

单机版测评工作台。通过子进程逐项运行 [GoECS v0.2.44](https://github.com/oneclickvirt/ecs/releases/tag/v0.2.44)，默认中文、关闭报告上传。每项会重新进行初始化，耗时可能比直接运行一次整套 GoECS 更长。

## 语言与上传

在「设置」中选简体中文或 English，保存后界面切换。三网 Ping、三网回程和路由追踪使用中文引擎，避免切换到国际节点或禁用项目。其余模块按所选语言生成报告。

设置保存在服务端，所有浏览器共享。后续手动和定时任务使用启动时的设置，不追溯历史。开启上传后，GoECS 会尝试将各单项文本报告发送到 paste.spiritlhl.net。报告可能包含 IP、主机和路由信息。历史中的「已允许上传」表示当时的配置，实际分享链接请查单项日志。关闭开关不撤回已上传的报告。

## 原生安装

Linux amd64 或 arm64，使用 systemd。安装 curl、unzip、openssl、ca-certificates 和 coreutils。解压对应架构的安装包到独立空目录，在该目录执行以下命令。安装包包含 Web 程序，安装时从 GitHub 下载并校验官方引擎。源码安装需先安装 Go 1.26.3 或更高版本。

```sh
sudo sh install.sh
sudo systemctl status goecs-web
```

服务使用动态非特权用户，程序在 /opt/goecs-web，配置在 /etc/goecs-web.env，历史在 /var/lib/goecs-web。用 sudoedit 修改密码后重启服务。卸载时执行 sudo systemctl disable --now goecs-web，移除 /etc/systemd/system/goecs-web.service 后执行 sudo systemctl daemon-reload。程序、配置和记录保留供自行备份。

## Docker Compose

在源码目录或 Docker 安装包解压目录执行。已有 .env 时请保留原密码。

```sh
test -e .env || (umask 077; echo "WEB_PASSWORD=$(openssl rand -hex 20)" > .env)
docker compose up -d --build
docker compose logs --tail 20
```

需要能访问 Docker Hub、Alpine 软件源和 GitHub。历史在 ./data，执行 docker compose down 后保留。请勿让多个实例共享同一个数据目录。Docker 读到的是容器的资源限制和网络环境，可能与宿主机不同。容器无需 privileged。

## 访问和使用

两种安装方式都只向宿主机回环地址发布 8787。用户名 admin，密码查看服务器上的 /etc/goecs-web.env 或项目 .env 中的 WEB_PASSWORD。请勿将密码、原始报告或日志发到公开渠道。远程访问时，在电脑上建立 SSH 隧道，将 user@host 替换为实际登录地址。

```sh
ssh -N -L 8787:127.0.0.1:8787 user@host
```

浏览器访问 http://127.0.0.1:8787/ 。请勿直接把 HTTP 端口开放到公网。

1. 新建测评可选 14 个模块，使用上游默认测试方法。每次只允许一组任务，单项限时 15 分钟。刷新页面或断开浏览器不会中断任务。进度按已结束的项目数计算，日志为点击时的快照。服务重启后未完成任务标记为中断。
2. 定时计划支持一个每日时段，按北京时间从开始时刻起每 5–240 分钟触发，结束时刻不含在内。忙时跳过，停机不补跑。默认关闭。建议先选晚高峰，每 30 分钟测试三网 Ping、TCP 握手和三网回程。硬件及测速可能占用大量资源或计费流量。
3. 最近 36 次 Ping 以采样顺序绘图。每次按运营商跨节点计算 P50 和 P95，排除 9999。有效节点变化会影响可比性。TCP 成功率来自 GoECS 平台目标握手汇总。这些是服务器到测试节点的快照，不能直接推算家庭宽带到 VPS 的丢包或代理速度。
4. 其他项目通过查看报告、下载 JSON 和日志查看上游数据及可用摘要。网络、系统权限和第三方数据源可能影响结果。完成仅说明模块执行状态。原始报告可能含 IP 信息，长期运行请留意存储占用，目前不自动清理。
5. Linux 开发环境运行 go test ./... 。前端嵌入二进制，修改后用 go build -o goecs-web . 重建，再运行安装脚本。
