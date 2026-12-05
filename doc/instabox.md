# subs-check 部署到 InstaBox 保姆级教程

> 适用代码：分支 `feat/nested-sub-links`（带"嵌套订阅链接"/聚合订阅支持）
> 用的方式：在 InstaBox 机器上 `git clone` 项目，用 Docker 构建并运行
> 全程在你自己电脑上敲命令，机器里的操作都通过 `instabox exec` 代跑，不用手动 SSH

---

## 0. 先认识几个名字

| 名字 | 是什么 | 本教程里的值 |
| --- | --- | --- |
| InstaBox 机器 | 云上的一台 Linux，有 root、有 Docker | 名字叫 `subs` |
| 项目目录 | 你电脑上的代码 | `F:\my_github\subs-check` |
| 面板地址 | 部署完在浏览器打开的地址 | `https://<发布出来的地址>/admin` |
| 面板密码 | 用环境变量 `API_KEY` 设置 | 你自己定 |

后面所有命令里的 `subs` 都是机器名。你机器叫别的名字，就把 `subs` 换掉。

---

## 1. 准备：登录 InstaBox，创建机器

### 1.1 安装/登录 CLI

打开 PowerShell 或 Git Bash，执行：

```bash
npx instabox@latest login
```

会弹出浏览器让你登录/授权，点同意，回到终端看到登录成功即可。只需要做一次。

### 1.2 创建一台机器

```bash
instabox create --name subs
```

等 1 分钟左右。用下面命令确认它已经在跑：

```bash
instabox ls
```

看到 `subs` 且状态是 `running` 就对了。

### 1.3 关掉"自动暂停"（很重要）

InstaBox 机器默认空闲 30 分钟就自动暂停，暂停期间定时检测不会跑。

```bash
instabox auto-suspend subs 0
```

`0` 表示永不自动暂停。代价是按运行时长计费，自己权衡。

---

## 2. 把项目代码放到机器上

```bash
instabox exec subs -- 'cd /data && setsid nohup git clone --depth 1 -b feat/nested-sub-links https://github.com/HelenTim/xu-sub-check.git > /data/clone.log 2>&1 < /dev/null & echo 已开始克隆'
```

说明：

- `/data` 是机器上的持久盘，暂停、重启都不丢；家目录也在它下面。
- 这条命令会**立刻返回**，克隆在后台跑。仓库里提交了 8 个平台的 node 二进制，总共约 250 MB，正常 1 分钟内完成。
- `setsid nohup ... &` 的意思是"丢到后台跑，别因为命令结束就中断"。

等 30 秒左右检查是否完成：

```bash
instabox exec subs -- 'tail -3 /data/clone.log; ls /data/xu-sub-check | head'
```

看到 `assets`、`Dockerfile`、`go.mod` 这些文件就是好了。

---

## 3. 构建 Docker 镜像

> 为什么要后台跑：`instabox exec` 单条命令最多 600 秒，构建第一次要下基础镜像和 Go 依赖，可能超过 10 分钟，所以同样丢后台。

```bash
instabox exec subs -- 'cd /data/xu-sub-check && setsid nohup docker build -t xu-sub-check:latest . > /data/build.log 2>&1 < /dev/null & echo 已开始构建'
```

每 1~2 分钟看一次进度：

```bash
instabox exec subs -- 'tail -3 /data/build.log'
```

构建成功的标志是下面这条命令能列出镜像：

```bash
instabox exec subs -- 'docker images xu-sub-check'
```

第一次一般 5~10 分钟。如果 `tail` 里出现 `ERROR`、`failed to solve` 之类的报错，把最后 20 行发我。

> 小提示：如果报 `permission denied`，是因为机器上的登录用户没直接操作 Docker 的权限，把命令里的 `docker` 换成 `sudo docker` 重试。

---

## 4. 启动容器

把 `换成你的密码` 替换成你自己的密码（字母数字和 `-_.~` 最稳），然后整段执行：

```bash
instabox exec subs -- 'docker run -d --name subs-check -p 8199:8199 -p 8299:8299 -e API_KEY=换成你的密码 -v /data/subs-check/config:/app/config -v /data/subs-check/output:/app/output --restart unless-stopped xu-sub-check:latest'
```

每个参数什么意思：

| 参数 | 作用 |
| --- | --- |
| `-d` | 后台运行 |
| `--name subs-check` | 容器叫这个名字，后面 restart/logs 都用它 |
| `-p 8199:8199` | Web 面板端口 |
| `-p 8299:8299` | 内置 sub-store 端口（不对外发布就没人能访问） |
| `-e API_KEY=...` | 面板密钥，浏览器里要填它 |
| `-v .../config:/app/config` | 配置持久化，容器删了配置还在 |
| `-v .../output:/app/output` | 检测结果、订阅文件持久化 |
| `--restart unless-stopped` | 机器重启后自动拉起 |

检查是否起来了：

```bash
instabox exec subs -- 'docker ps --filter name=subs-check --format "{{.Status}}"'
instabox exec subs -- 'docker logs subs-check 2>&1 | tail -20'
```

正常会看到类似 `启用Web控制面板 ... api-key=你的密码` 的日志，以及 `Up x seconds` 的状态。

---

## 5. 发布面板端口，拿到访问地址

```bash
instabox port publish subs 8199 --private --name subs-check
```

会打印一个 `https://...` 的地址，复制保存（`--private` 的链接只显示一次，丢了重新 publish 一次就行）。

浏览器打开：

```
https://<刚才的地址>/admin
```

页面上的「API 密钥」输入框里填第 4 步设置的那个密码，然后保存/连接。之后浏览器会记住。

> 为什么用 `--private`：项目面板本身没有登录页，只靠 `API_KEY` 保护接口；私有链接再加一层 token，别人就算猜到地址也进不来。

---

## 6. 改配置：把你的订阅链接加进去

配置在机器上的 `/data/subs-check/config/config.yaml`。改法：拉回本地 → 改 → 推回去 → 重启。

### 6.1 拉回本地

在项目目录下（`F:\my_github\subs-check`）：

```bash
instabox pull subs /data/subs-check/config/config.yaml ./config.yaml
```

### 6.2 编辑

用记事本 / VS Code 打开 `config.yaml`，找到 `sub-urls:`，把你的订阅链接按格式加进去：

```yaml
sub-urls:
  # 普通订阅
  - "https://example.com/sub?token=xxx"
  # 聚合订阅/订阅组：返回一批订阅链接的那种，直接放进来就行
  - "https://example.com/group?token=yyy#我的聚合"
  # 结尾的 #备注 会加到节点名字后面，方便区分来源
```

第一次部署只改这里就够了。其他常改项：

| 配置项 | 说明 |
| --- | --- |
| `listen-port` | 保持 `":8199"`，别动 |
| `node-type` | 只测某几种协议，比如只留 `ss`、`vmess` |
| `concurrent` / `media-concurrent` / `speed-concurrent` | 同时检测多少个节点，小内存机器调到 50 / 10 / 5 |
| `api-key` | **保持空**，否则会覆盖 `API_KEY` 环境变量 |

### 6.3 推回去并重启

```bash
instabox cp ./config.yaml subs:/data/subs-check/config/config.yaml
instabox exec subs -- 'docker restart subs-check'
```

### 6.4 看日志确认开始干活

```bash
instabox exec subs -- 'docker logs --tail 30 subs-check'
```

---

## 7. 确认"嵌套订阅"新功能生效

用聚合链接时，日志里应该出现类似这一行：

```
展开嵌套订阅 source=本地配置 url=https://... 子订阅=3 节点=xx
```

看到它就说明新功能在工作。如果只有 `订阅链接没有proxies` 或 0 个节点，把那条链接的响应内容（前几行，敏感信息打码）发我，我按你的格式再加。

---

## 8. 日常运维

| 想做什么 | 命令 |
| --- | --- |
| 看实时日志 | `instabox exec subs -- 'docker logs -f --tail 50 subs-check'`（Ctrl-C 退出） |
| 重启 | `instabox exec subs -- 'docker restart subs-check'` |
| 看状态 | `instabox exec subs -- 'docker ps --filter name=subs-check'` |
| 停止 | `instabox exec subs -- 'docker stop subs-check'` |
| 删除容器（配置不丢） | `instabox exec subs -- 'docker rm -f subs-check'` |

### 更新代码

```bash
instabox exec subs -- 'cd /data/xu-sub-check && setsid nohup sh -c "git pull && docker build -t xu-sub-check:latest ." > /data/build.log 2>&1 < /dev/null & echo 已开始更新'
instabox exec subs -- 'tail -3 /data/build.log'
```

镜像构建好后重启容器：

```bash
instabox exec subs -- 'docker restart subs-check'
```

### 改密码

```bash
instabox exec subs -- 'docker rm -f subs-check'
```

然后用新密码重新执行第 4 步的 `docker run`，配置和结果都还在。

---

## 9. 安全须知（务必看）

- `API_KEY` 只保护 `/api/*`（面板的读写接口）。页面本身能打开，但没有密钥拿不到数据。
- **不受保护**的地址：`/all.yaml`、`/all.txt`、`/base64.txt`、`/mihomo.yaml`、`/sub/*`、`/export/*` —— 拿到 URL 就能下你的节点。
- 8299 的 sub-store **完全没有鉴权**，所以别 publish 8299；要对外也套一层。
- 想给所有地址都加密码：见附录 B（Caddy Basic Auth）。
- 只想自己用：见附录 C（SSH 隧道，完全不对公网暴露）。

---

## 10. 常见问题

**Q1：`instabox exec` 报超时/命令被 kill**
单条命令默认 60 秒、最多 600 秒。耗时的事（clone、build）用 `setsid nohup ... &` 丢后台，再 tail 日志。

**Q2：`docker build` 卡在拉 `golang:alpine` 或报网络错误**
机器拉 Docker Hub 不稳。换个时间重试，或给 Docker 配镜像加速；实在不行走附录 A，直接传我编好的二进制，完全不用构建。

**Q3：设置了 `API_KEY` 但面板不要密码/要的密码不对**
`config.yaml` 里的 `api-key` 有值时优先用配置里的，环境变量会被忽略。把它改成 `api-key: ""`（两个引号中间空着），再 `docker restart subs-check`。

**Q4：`instabox port publish` 报错**
端口必须在 1024–65535，且只能发布 HTTP 服务；8199 没问题。每台机器最多 16 个公开端口。

**Q5：机器睡过去，检测不跑了**
执行 `instabox auto-suspend subs 0`。机器暂停时内存保留，访问公网地址会唤醒，但暂停期间 cron 不触发。

**Q6：改了配置不生效**
`docker restart subs-check`。容器里的文件监听对挂载目录不一定可靠。

**Q7：机器内存不够 / 检测卡死**
把 `concurrent`、`media-concurrent`、`speed-concurrent` 调小，或换更大的机器规格。

**Q8：忘了面板密码**
`docker rm -f subs-check` 后重新 `docker run`（第 4 步），配置不丢。

---

## 附录 A：不用 Docker，直接传二进制（最快、不联网构建）

前提：二进制要在你自己电脑上编。项目里已经编好一个：`F:\my_github\subs-check\build\subs-check_linux_amd64`。

如果以后改了代码，重新编（在项目目录、Git Bash 里）：

```bash
cd /f/my_github/subs-check
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath \
  -ldflags "-s -w -X main.Version=dev -X main.CurrentCommit=$(git rev-parse --short HEAD)" \
  -o build/subs-check_linux_amd64 .
```

机器是 arm64 的话把 `GOARCH=amd64` 换成 `arm64`（用 `instabox exec subs -- uname -m` 确认，`x86_64` 用 amd64，`aarch64` 用 arm64）。

上传并运行：

```bash
instabox cp -p ./build/subs-check_linux_amd64 subs:/data/subs-check/subs-check
instabox exec subs -- 'chmod +x /data/subs-check/subs-check'
instabox exec subs -- 'cd /data/subs-check && setsid nohup ./subs-check > run.log 2>&1 < /dev/null & sleep 2; tail -5 run.log'
```

配置同样在 `/data/subs-check/config/config.yaml`。

重启程序：

```bash
instabox exec subs -- 'pkill -x subs-check; cd /data/subs-check && setsid nohup ./subs-check > run.log 2>&1 < /dev/null & sleep 2; tail -5 run.log'
```

开机自启（可选）：

```bash
instabox exec subs -- 'sudo tee /usr/local/lib/instabox/data-init.d/subs-check.sh >/dev/null <<"EOF"
#!/bin/sh
cd /data/subs-check && setsid nohup ./subs-check > run.log 2>&1 < /dev/null &
EOF
sudo chmod +x /usr/local/lib/instabox/data-init.d/subs-check.sh'
```

---

## 附录 B：给整个面板加 Basic Auth（Caddy）

项目自带 `API_KEY` 只保护接口；想连页面、订阅地址一起保护，用 Caddy 反代加密码。

1. 让应用只监听本机回环：

```bash
instabox exec subs -- 'docker rm -f subs-check'
instabox exec subs -- 'docker run -d --name subs-check -p 127.0.0.1:8199:8199 -p 127.0.0.1:8299:8299 -e API_KEY=换成你的密码 -v /data/subs-check/config:/app/config -v /data/subs-check/output:/app/output --restart unless-stopped xu-sub-check:latest'
```

2. 生成密码哈希（把 `你的密码` 换掉）：

```bash
instabox exec subs -- 'docker run --rm caddy:2 caddy hash-password --plaintext "你的密码"'
```

复制输出的 `$2a$14$...` 这一整行。

3. 写 Caddyfile（把 `<哈希>` 换成上一步的输出）：

```bash
instabox exec subs -- 'mkdir -p /data/subs-check/caddy && cat > /data/subs-check/caddy/Caddyfile <<"EOF"
:8080 {
    basic_auth {
        admin <哈希>
    }
    reverse_proxy 127.0.0.1:8199
}
EOF'
```

4. 启动 Caddy：

```bash
instabox exec subs -- 'docker run -d --name subs-check-auth --network host -v /data/subs-check/caddy/Caddyfile:/etc/caddy/Caddyfile --restart unless-stopped caddy:2'
```

5. 发布 8080，访问时浏览器会弹登录框（用户名 `admin`，密码是你设的）：

```bash
instabox port publish subs 8080 --private --name subs-check-auth
```

---

## 附录 C：完全不对公网暴露（SSH 隧道）

```bash
instabox ssh subs -L 8199:127.0.0.1:8199
```

保持这个终端别关，本机浏览器打开 `http://127.0.0.1:8199/admin`。此时不用发布端口，也不用密码。

---

## 附录 D：命令速查

```bash
# 机器
instabox ls
instabox create --name subs
instabox auto-suspend subs 0

# 代码
instabox exec subs -- 'ls /data/xu-sub-check'

# 构建
instabox exec subs -- 'cd /data/xu-sub-check && setsid nohup docker build -t xu-sub-check:latest . > /data/build.log 2>&1 < /dev/null & echo ok'
instabox exec subs -- 'tail -3 /data/build.log'

# 运行
instabox exec subs -- 'docker run -d --name subs-check -p 8199:8199 -p 8299:8299 -e API_KEY=密码 -v /data/subs-check/config:/app/config -v /data/subs-check/output:/app/output --restart unless-stopped xu-sub-check:latest'

# 运维
instabox exec subs -- 'docker ps --filter name=subs-check'
instabox exec subs -- 'docker logs --tail 30 subs-check'
instabox exec subs -- 'docker restart subs-check'

# 配置
instabox pull subs /data/subs-check/config/config.yaml ./config.yaml
instabox cp ./config.yaml subs:/data/subs-check/config/config.yaml

# 发布端口
instabox port publish subs 8199 --private --name subs-check
```
