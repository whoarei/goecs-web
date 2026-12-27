# GoECS SpeedTest 客户端

在 GoECS Web 的「测速服务器」设置计划，点击「开启测速」。为每台设备填写可选的备注，复制一次对应系统的命令，粘贴到 PowerShell 或 Linux 的 sh 终端。命令只允许单台设备接入，最长 10 分钟有效。请仅执行可信管理员签发的命令，勿在公开场合粘贴。

程序会先校验 SHA-256，再在当前终端执行，正常结束时清理临时文件。不会注册开机启动项、后台服务或操作系统定时任务。按 Ctrl+C 退出。停止指定设备或关闭测速入口后，服务端会撤销授权。等待中的进程在下次轮询时退出。

## 手动运行

如需自行编译，可在仓库根目录运行 `go build -o goecs-speedtest ./cmd/goecs-speedtest`，Windows 输出文件名加 `.exe`。发布脚本 `sh build-clients.sh` 会在 `internal/librespeed/bundle/` 中生成 Windows 和 Linux 的 amd64、arm64 版本。

直接运行程序后粘贴**网页测速邀请链接**，输入不会回显。也可以通过标准输入提供一行。网页邀请与一键接入码分开授权，手动运行不会获取管理页的重复计划。与新版服务通信时，每轮的测量参数和排队由服务器决定。

```sh
./goecs-speedtest
./goecs-speedtest --interface eth0 --every 15m --count 4
./goecs-speedtest --source 192.168.1.23 --start 19:00 --every 15m --count 16 --json
```

- `--interface` 选择本机已连接的网卡，使用该网卡的 IPv4 地址。指定单个地址时改用 `--source`，示例 IP 需替换。省略两项时走系统路由，系统 VPN 可能影响出口。
- `--every` 和 `--count` 用于手动运行的本地计划，含第一轮。可用 `--start HH:MM` 指定本地开始时间。手动计划按原时间点执行，错过的轮次不补跑。管理页下发的计划从实际获准开测的时间计算间隔。
- `--json` 按行输出结果，`Saved` 为 true 表示服务端确认保存。`--join` 供一键命令调用，不能与本地计划、时长或网卡参数混用。`--licenses` 打印 Go 和所用扩展库的许可。

测量参数与限制详见[项目说明](../../README.md#测速服务器)。
