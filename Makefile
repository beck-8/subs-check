# 使用 bash 作为默认 shell
SHELL=/usr/bin/env bash

# 定义变量
BINARY := subs-check
COMMIT := $(shell git rev-parse --short HEAD)
COMMIT_TIMESTAMP := $(shell git log -1 --format=%ct)
VERSION := $(shell git describe --tags --abbrev=0)
GO_BIN := go
ASSET_PREPARE = GOOS=$(shell $(GO_BIN) env GOHOSTOS) GOARCH=$(shell $(GO_BIN) env GOHOSTARCH) $(GO_BIN) run ./internal/cmd/prepare-assets
BUILD_PLATFORM = $(shell $(GO_BIN) env GOOS)/$(shell $(GO_BIN) env GOARCH)

# 构建标志
CGO_ENABLED := 0
FLAGS := -trimpath
LDFLAGS := -s -w -X main.Version=$(VERSION) -X main.CurrentCommit=$(COMMIT)

# 声明伪目标
.PHONY: all build run gotool clean help prepare-assets prepare-assets-all prepare-node prepare-node-all linux-amd64 linux-arm64 linux-arm linux-386 windows-amd64 windows-arm64 windows-386 darwin-amd64 darwin-arm64 build-all

# 默认目标：整理代码并编译当前环境
all:  build

# 默认构建：当前环境
build: prepare-assets
	$(GO_BIN) build -o $(BINARY) $(FLAGS) -ldflags "$(LDFLAGS)"

prepare-assets:
	$(ASSET_PREPARE) $(BUILD_PLATFORM)

prepare-assets-all:
	$(ASSET_PREPARE) all

prepare-node:
	$(ASSET_PREPARE) -only node $(BUILD_PLATFORM)

prepare-node-all:
	$(ASSET_PREPARE) -only node all

# 清理
clean:
	@if [ -f $(BINARY) ]; then rm -f $(BINARY); fi
	@rm -rf build/

# Linux 平台 (4 个)
linux-amd64:
	$(ASSET_PREPARE) linux/amd64
	CGO_ENABLED=$(CGO_ENABLED) GOOS=linux GOARCH=amd64 $(GO_BIN) build -o $(BINARY)_linux_amd64 $(FLAGS) -ldflags "$(LDFLAGS)"

linux-arm64:
	$(ASSET_PREPARE) linux/arm64
	CGO_ENABLED=$(CGO_ENABLED) GOOS=linux GOARCH=arm64 $(GO_BIN) build -o $(BINARY)_linux_arm64 $(FLAGS) -ldflags "$(LDFLAGS)"

linux-arm:
	$(ASSET_PREPARE) linux/arm
	CGO_ENABLED=$(CGO_ENABLED) GOOS=linux GOARCH=arm GOARM=7 $(GO_BIN) build -o $(BINARY)_linux_armv7 $(FLAGS) -ldflags "$(LDFLAGS)"

linux-386:
	$(ASSET_PREPARE) linux/386
	CGO_ENABLED=$(CGO_ENABLED) GOOS=linux GOARCH=386 $(GO_BIN) build -o $(BINARY)_linux_386 $(FLAGS) -ldflags "$(LDFLAGS)"

# Windows 平台 (3 个)
windows-amd64:
	$(ASSET_PREPARE) windows/amd64
	CGO_ENABLED=$(CGO_ENABLED) GOOS=windows GOARCH=amd64 $(GO_BIN) build -o $(BINARY)_windows_amd64.exe $(FLAGS) -ldflags "$(LDFLAGS)"

windows-arm64:
	$(ASSET_PREPARE) windows/arm64
	CGO_ENABLED=$(CGO_ENABLED) GOOS=windows GOARCH=arm64 $(GO_BIN) build -o $(BINARY)_windows_arm64.exe $(FLAGS) -ldflags "$(LDFLAGS)"

windows-386:
	$(ASSET_PREPARE) windows/386
	CGO_ENABLED=$(CGO_ENABLED) GOOS=windows GOARCH=386 $(GO_BIN) build -o $(BINARY)_windows_386.exe $(FLAGS) -ldflags "$(LDFLAGS)"

# Darwin 平台 (2 个)
darwin-amd64:
	$(ASSET_PREPARE) darwin/amd64
	CGO_ENABLED=$(CGO_ENABLED) GOOS=darwin GOARCH=amd64 $(GO_BIN) build -o $(BINARY)_darwin_amd64 $(FLAGS) -ldflags "$(LDFLAGS)"

darwin-arm64:
	$(ASSET_PREPARE) darwin/arm64
	CGO_ENABLED=$(CGO_ENABLED) GOOS=darwin GOARCH=arm64 $(GO_BIN) build -o $(BINARY)_darwin_arm64 $(FLAGS) -ldflags "$(LDFLAGS)"

# 构建所有指定平台
build-all: prepare-assets-all
	@mkdir -p build
	@set -e; \
	CGO_ENABLED=$(CGO_ENABLED) GOOS=linux GOARCH=amd64 $(GO_BIN) build -o build/$(BINARY)_linux_amd64 $(FLAGS) -ldflags "$(LDFLAGS)"; \
	CGO_ENABLED=$(CGO_ENABLED) GOOS=linux GOARCH=arm64 $(GO_BIN) build -o build/$(BINARY)_linux_arm64 $(FLAGS) -ldflags "$(LDFLAGS)"; \
	CGO_ENABLED=$(CGO_ENABLED) GOOS=linux GOARCH=arm GOARM=7 $(GO_BIN) build -o build/$(BINARY)_linux_armv7 $(FLAGS) -ldflags "$(LDFLAGS)"; \
	CGO_ENABLED=$(CGO_ENABLED) GOOS=linux GOARCH=386 $(GO_BIN) build -o build/$(BINARY)_linux_386 $(FLAGS) -ldflags "$(LDFLAGS)"; \
	CGO_ENABLED=$(CGO_ENABLED) GOOS=windows GOARCH=amd64 $(GO_BIN) build -o build/$(BINARY)_windows_amd64.exe $(FLAGS) -ldflags "$(LDFLAGS)"; \
	CGO_ENABLED=$(CGO_ENABLED) GOOS=windows GOARCH=arm64 $(GO_BIN) build -o build/$(BINARY)_windows_arm64.exe $(FLAGS) -ldflags "$(LDFLAGS)"; \
	CGO_ENABLED=$(CGO_ENABLED) GOOS=windows GOARCH=386 $(GO_BIN) build -o build/$(BINARY)_windows_386.exe $(FLAGS) -ldflags "$(LDFLAGS)"; \
	CGO_ENABLED=$(CGO_ENABLED) GOOS=darwin GOARCH=amd64 $(GO_BIN) build -o build/$(BINARY)_darwin_amd64 $(FLAGS) -ldflags "$(LDFLAGS)"; \
	CGO_ENABLED=$(CGO_ENABLED) GOOS=darwin GOARCH=arm64 $(GO_BIN) build -o build/$(BINARY)_darwin_arm64 $(FLAGS) -ldflags "$(LDFLAGS)"

# 帮助信息
help:
	@echo "make              - 整理 Go 代码并编译当前环境的二进制文件"
	@echo "make build        - 编译当前环境的二进制文件"
	@echo "make prepare-assets - 下载并校验当前平台的 Node.js 和 Sub-Store"
	@echo "make prepare-assets-all - 下载并校验所有发行平台的内置资源"
	@echo "make prepare-node - 下载并校验当前平台的内置 Node.js"
	@echo "make prepare-node-all - 下载并校验所有发行平台的内置 Node.js"
	@echo "make run          - 直接运行 Go 代码"
	@echo "make gotool       - 运行 Go 工具 'mod tidy', 'fmt' 和 'vet'"
	@echo "make clean        - 移除二进制文件和构建目录"
	@echo "make linux-amd64  - 编译 Linux/amd64 二进制文件"
	@echo "make linux-arm64  - 编译 Linux/arm64 二进制文件"
	@echo "make linux-arm    - 编译 Linux/armv7 二进制文件"
	@echo "make linux-386    - 编译 Linux/386 二进制文件"
	@echo "make windows-amd64 - 编译 Windows/amd64 二进制文件"
	@echo "make windows-arm64 - 编译 Windows/arm64 二进制文件"
	@echo "make windows-386  - 编译 Windows/386 二进制文件"
	@echo "make darwin-amd64 - 编译 macOS/amd64 二进制文件"
	@echo "make darwin-arm64 - 编译 macOS/arm64 二进制文件"
	@echo "make build-all    - 编译所有指定平台的二进制文件到 build/ 目录"
	@echo "make help         - 显示此帮助信息"
