# Yet Another Pod File Agent - 一个简易的边车程序，可以使你在清凉的夏夜进行无忧的安眠

## 项目描述

这是一个简单的file agent，提供基于 `HTTP/1.1` / `h2c` 的 `protobuf gRPC connect` 服务（默认监听 `:8080`，也支持 Unix Domain Socket 不占用任何容器端口），它可以做到：
1. 获取 指定根目录 及其子目录的所有数据信息
2. 接受上传数据至 指定根目录 及其子目录
3. 下载 指定根目录 及其子目录的文件
4. 移动，复制或删除 指定根目录 里面的文件夹或文件

### 监听模式与 UDS 桥接

- 默认直接启动 `./yapfa` 监听 `tcp://:8080`（保持向后兼容）。
- 可通过 `--listen` 或环境变量 `YAPFA_LISTEN` 指定监听地址，例如 `YAPFA_LISTEN=unix:///tmp/yapfa.sock`（权限 `0600`，退出自动清理，**不占用 Pod 内任何 TCP/UDP 端口**）。
- 使用 UDS 模式时，宿主机/控制面可通过 `pods/exec` 执行 `./yapfa dial /tmp/yapfa.sock` 将 `stdin/stdout` 桥接到 Unix Socket。

**特别注意：没有鉴权！这个项目最适合使用的方法是作为主pod的辅助pod使用！！！**

文件操作通过 Go `os.Root` 绑定 `/data`，进程启动时打开根目录，失败则退出；停止 HTTP 服务后关闭根句柄。空路径或 `/` 表示数据根，前导 `/` 仍按数据根内路径处理。路径中的 `..` 和符号链接由根相对接口在每次操作时解析，不能离开 `/data`；允许指向根内的相对符号链接，不允许绝对符号链接。磁盘用量仍按实际分配块统计，硬链接去重，不跟随符号链接重复统计目标。

开发与构建要求 Go 1.26.6 或更新版本。Docker 构建使用 `GOTOOLCHAIN=go1.26.6` 固定工具链，首次构建需可下载该工具链；基础镜像未指定未发布的 Go 镜像版本。

## 食用方式

添加在你 k8s 的 statefulset 里面，然后读读API文档，拉下来这个库，dial就好了(WIP...)

容器镜像地址：`ghcr.io/chi-net/yapfa`

根约束修复需要重新构建并部署镜像，旧 `v0.0.7` 服务镜像不会因客户端更新而改变。可执行 `docker build -t quicklet-yapfa:rooted .`，然后导入所有目标节点或发布至自有镜像仓库并固定 digest；QuickLet 后端通过 `api.k8s.file_agent_image` 指定该镜像。RPC 消息与客户端接口未变，仍兼容已有客户端。

## 开源协议

使用MIT协议开源，你爱咋用咋用，别来烦我。