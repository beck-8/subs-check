# subs-check 部署到 InstaBox（CLI 已就绪版）

> **前提**：你已经装好并登录了 InstaBox CLI，而且已经进入机器——`instabox sh 机器名` 或 `instabox ssh 机器名` 打开的那个终端。
> **本文约定**：没标注"在你自己电脑上"的命令，全部在**机器里的终端**执行。
> 适用代码：分支 `feat/nested-sub-links`（带嵌套订阅/聚合订阅支持）。

---

## 0. 名字对上

| 名字 | 是什么 |
| --- | --- |
| 机器名 | 你的 InstaBox 机器，下文用 `subs` 代替，替换成你自己的 |
| 项目目录 | 机器上的 `/data/xu-sub-check`（`/data` 是持久盘，暂停重启都不丢） |
| 配置 | 机器上的 `/data/subs-check/config/config.yaml` |
| 面板 | `https://<发布出来的地址>/admin`，密码用环境变量 `API_KEY` |

---

## 1. 确认机器环境

在机器终端里：

```bash
uname -m
docker --version
git --version
df -h /data | tail -1
```

- `uname -m` 是 `x86_64` 或 `aarch64`，后面构建自动适配，不用管。
- 三条都能打印出版本号就继续。缺 `git` 就装：

```bash
sudo apt-get update && sudo apt-get install -y git
```

（`apt-get` 报 command not found 说明是别的发行版，换成 `sudo dnf install -y git` 或 `sudo apk add git`。）

缺 `docker` 的话这台机器模板不对，回你电脑上重建一台：`instabox create --name subs`。

---

## 2. 拉代码

```bash
cd /data
git clone --depth 1 -b feat/nested-sub-links https://github.com/HelenTim/xu-sub-check.git
```

- 约 250 MB（仓库里提交了 8 个平台的 node 二进制），一般 1 分钟内。
- 中途断了就 `rm -rf /data/xu-sub-check` 重来。
- 完成标志：

```bash
ls /data/xu-sub-check
```

能看到 `Dockerfile`、`go.mod`、`assets` 就是好了。

---

## 3. 构建镜像

```bash
cd /data/xu-sub-check
docker build -t xu-sub-check:latest .
```

第一次 5~10 分钟（下基础镜像 + Go 依赖），屏幕会滚很多日志，最后出现 `naming to docker.io/library/xu-sub-check:latest` 或 `DONE` 就是成功。

怕 SSH 断线白跑，可以用后台方式，再 tail：

```bash
cd /data/xu-sub-check
nohup docker build -t xu-sub-check:latest . > /data/build.log 2>&1 &
tail -f /data/build.log          # 看着跑，Ctrl-C 只退出查看，不影响构建
```

成功标志（任意时刻可查）：

```bash
docker images | grep xu-sub-check
```

有 `xu-sub-check   latest   ...` 这一行就行。报 `permission denied` 就给 `docker` 加 `sudo`。

---

## 4. 启动容器

把 `换成你的密码` 替换成你自己的密码（字母数字和 `-_.~` 最稳）：

```bash
docker run -d --name subs-check \
  -p 8199:8199 -p 8299:8299 \
  -e API_KEY=换成你的密码 \
  -v /data/subs-check/config:/app/config \
  -v /data/subs-check/output:/app/output \
  --restart unless-stopped \
  xu-sub-check:latest
```

| 参数 | 作用 |
| --- | --- |
| `-p 8199:8199` | Web 面板端口 |
| `-p 8299:8299` | 内置 sub-store 端口（不发布到公网就没人能访问） |
| `-e API_KEY=...` | 面板密钥，浏览器里要填它 |
| `-v .../config:/app/config` | 配置持久化，删容器也不丢 |
| `-v .../output:/app/output` | 检测结果、订阅文件持久化 |
| `--restart unless-stopped` | 机器重启后自动拉起 |

检查是否起来：

```bash
docker ps --filter name=subs-check
docker logs --tail 30 subs-check
```

- 状态列看到 `Up ...`；
- 日志里看到 `启用Web控制面板 ... api-key=换成你的密码`；
- 还可以 `curl -s localhost:8199/api/status -H "X-API-Key: 换成你的密码"` 返回 JSON 就说明接口通了。

---

## 5. 发布端口（**这步在你自己电脑上**，不是在机器里）

新开一个你电脑上的终端（机器里的那个可以先挂着），执行：

```bash
instabox port publish subs 8199 --private --name subs-check
```

打印一个 `https://...` 地址，复制保存（`--private` 的链接只显示一次，丢了重新 publish 即可）。不想用命令行，也可以在 InstaBox 面板里机器详情的 Ports 页点发布。

然后浏览器打开：

```
https://<刚才的地址>/admin
```

页面里的「API 密钥」输入框填第 4 步的密码。之后浏览器会记住。

顺便把你电脑上的自动暂停关掉（不关的话空闲 30 分钟机器会睡，睡了定时检测不跑）：

```bash
instabox auto-suspend subs 0
```

---

## 6. 改配置：加你的订阅链接（回机器终端）

```bash
nano /data/subs-check/config/config.yaml
```

nano 用法：方向键移动，改完 `Ctrl+O` 回车保存，`Ctrl+X` 退出。

找到 `sub-urls:`，把链接加进去：

```yaml
sub-urls:
  # 普通订阅
  - "https://example.com/sub?token=xxx"
  # 聚合订阅/订阅组：返回一批订阅链接的那种，直接放进来
  - "https://example.com/group?token=yyy#我的聚合"
  # 结尾的 #备注 会加到节点名字后面，方便区分来源
```

常改的几项：

| 配置项 | 说明 |
| --- | --- |
| `listen-port` | 保持 `":8199"`，不要改 |
| `node-type` | 只测某几种协议，比如只留 `ss`、`vmess` |
| `concurrent` / `media-concurrent` / `speed-concurrent` | 并发检测数量，小内存机器调到 50 / 10 / 5 |
| `api-key` | **保持空**（`api-key: ""`），否则会覆盖 `API_KEY` 环境变量 |

保存后重启：

```bash
docker restart subs-check
docker logs --tail 30 subs-check
```

---

## 7. 确认"嵌套订阅"生效

用聚合链接时，日志里应该出现类似：

```
展开嵌套订阅 source=本地配置 url=https://... 子订阅=3 节点=xx
```

看到它就说明新功能在工作。如果只有 `订阅链接没有proxies` 或者拿到 0 个节点，把那条链接的响应前几行（敏感信息打码）发我，我按你的格式补。

---

## 8. 日常运维（都在机器终端里）

| 想做什么 | 命令 |
| --- | --- |
| 看实时日志 | `docker logs -f --tail 50 subs-check`（`Ctrl-C` 只退出查看） |
| 重启 | `docker restart subs-check` |
| 看状态 | `docker ps --filter name=subs-check` |
| 停止 | `docker stop subs-check` |
| 删容器（配置不丢） | `docker rm -f subs-check` |

### 更新代码

```bash
cd /data/xu-sub-check
git pull
docker build -t xu-sub-check:latest .
docker restart subs-check
```

### 改密码

```bash
docker rm -f subs-check
```

再用新密码重跑第 4 步的 `docker run`，配置和结果都还在。

---

## 9. 安全须知

- `API_KEY` 只保护 `/api/*`（面板读写的接口）。页面本身能打开，但没密钥拿不到数据。
- **不受保护**的地址：`/all.yaml`、`/all.txt`、`/base64.txt`、`/mihomo.yaml`、`/sub/*`、`/export/*` —— 拿到 URL 就能下你的节点。
- 8299 的 sub-store **完全没有鉴权**，所以别 publish 8299。
- 想给所有地址都加密码：附录 B（Caddy Basic Auth）。
- 只想自己用，不对公网暴露：附录 C（SSH 隧道）。

---

## 10. 常见问题

**Q1：`docker build` 卡住 / 拉不到 `golang:alpine`**
机器拉 Docker Hub 不稳。等一会儿重试，或给 Docker 配镜像加速；实在不行走附录 A，直接传现成二进制，跳过构建。

**Q2：设置了 `API_KEY` 但面板不认**
`config.yaml` 里 `api-key` 有值时优先用配置里的，环境变量被忽略。把它改成 `api-key: ""`，再 `docker restart subs-check`。

**Q3：`instabox port publish` 报错**
端口要 1024–65535 且是 HTTP 服务，8199 没问题；每台机器最多 16 个公开端口。这条命令要在**你自己电脑**上跑。

**Q4：机器睡了，检测不跑**
你电脑上执行 `instabox auto-suspend subs 0`。机器暂停时内存保留，访问公网地址会唤醒，但暂停期间 cron 不触发。

**Q5：改了配置不生效**
`docker restart subs-check`。容器内对挂载目录的文件监听不一定可靠。

**Q6：内存不够 / 检测卡死**
调小 `concurrent`、`media-concurrent`、`speed-concurrent`，或换更大的机器规格。

**Q7：忘了面板密码**
`docker rm -f subs-check` 后重新 `docker run`（第 4 步），配置不丢。

---

## 附录 A：不用 Docker，直接跑二进制（最快、不用构建）

在**你自己电脑**的 Git Bash 里进项目目录：

```bash
cd /f/my_github/subs-check
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
  -ldflags "-s -w -X main.Version=dev -X main.CurrentCommit=$(git rev-parse --short HEAD)" \
  -o build/subs-check_linux_amd64 .
```

（机器是 arm64 就把 `GOARCH=amd64` 换成 `arm64`；`uname -m` 显示 `aarch64` 就是 arm64。）

传到机器（命令在你自己电脑上跑）：

```bash
instabox cp -p ./build/subs-check_linux_amd64 subs:/data/subs-check/subs-check
```

回到机器终端：

```bash
chmod +x /data/subs-check/subs-check
cd /data/subs-check && setsid nohup ./subs-check > run.log 2>&1 < /dev/null &
sleep 2; tail -5 run.log
```

配置同样在 `/data/subs-check/config/config.yaml`。重启：

```bash
pkill -x subs-check
cd /data/subs-check && setsid nohup ./subs-check > run.log 2>&1 < /dev/null &
```

开机自启（可选，机器终端里）：

```bash
sudo tee /usr/local/lib/instabox/data-init.d/subs-check.sh >/dev/null <<"EOF"
#!/bin/sh
cd /data/subs-check && setsid nohup ./subs-check > run.log 2>&1 < /dev/null &
EOF
sudo chmod +x /usr/local/lib/instabox/data-init.d/subs-check.sh
```

---

## 附录 B：整个面板加 Basic Auth（Caddy）

机器的终端里：

```bash
docker rm -f subs-check
docker run -d --name subs-check \
  -p 127.0.0.1:8199:8199 -p 127.0.0.1:8299:8299 \
  -e API_KEY=换成你的密码 \
  -v /data/subs-check/config:/app/config \
  -v /data/subs-check/output:/app/output \
  --restart unless-stopped \
  xu-sub-check:latest

# 生成密码哈希，把 你的密码 换掉，复制输出的 $2a$14$... 整行
docker run --rm caddy:2 caddy hash-password --plaintext "你的密码"

mkdir -p /data/subs-check/caddy
cat > /data/subs-check/caddy/Caddyfile <<"EOF"
:8080 {
    basic_auth {
        admin <粘贴哈希>
    }
    reverse_proxy 127.0.0.1:8199
}
EOF

docker run -d --name subs-check-auth --network host \
  -v /data/subs-check/caddy/Caddyfile:/etc/caddy/Caddyfile \
  --restart unless-stopped caddy:2
```

然后在你电脑上发布 8080：

```bash
instabox port publish subs 8080 --private --name subs-check-auth
```

访问时浏览器弹登录框，用户名 `admin`，密码是你设的。

---

## 附录 C：完全不对公网暴露（SSH 隧道，在你自己电脑上）

```bash
instabox ssh subs -L 8199:127.0.0.1:8199
```

保持这个终端别关，本机浏览器打开 `http://127.0.0.1:8199/admin`。不用发布端口，也不用密码。

注意：这条隧道连的是机器本机的 8199，所以第 4 步要用 `-p 127.0.0.1:8199:8199` 那种绑定方式（见附录 B 的 run 命令）。

---

## 附录 D：速查

```bash
# —— 机器终端里 ——
uname -m                                  # 架构
cd /data && git clone --depth 1 -b feat/nested-sub-links https://github.com/HelenTim/xu-sub-check.git
cd /data/xu-sub-check && docker build -t xu-sub-check:latest .
docker run -d --name subs-check -p 8199:8199 -p 8299:8299 -e API_KEY=密码 -v /data/subs-check/config:/app/config -v /data/subs-check/output:/app/output --restart unless-stopped xu-sub-check:latest
docker ps --filter name=subs-check
docker logs --tail 30 subs-check
docker restart subs-check
nano /data/subs-check/config/config.yaml

# —— 你自己电脑上 ——
instabox port publish subs 8199 --private --name subs-check
instabox auto-suspend subs 0
instabox ssh subs -L 8199:127.0.0.1:8199
```
