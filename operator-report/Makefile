# Custom configuration | 独立配置
SERVICE=operator-report
SERVICE_STYLE=operator_report
SERVICE_LOWER=operator-report
SERVICE_SNAKE=operator_report
SERVICE_DASH=operator-report

# The project version, if you don't use git, you should set it manually | 项目版本，如果不使用git请手动设置
# VERSION=$(shell git describe --tags --always)
VERSION=1.0.0

PROJECT_STYLE=go_zero

GOCTL ?= goctl
GO ?= go
GOFMT ?= gofmt "-s"
GOFILES := $(shell find . -name "*.go")

STYLE := go_zero
MODULE := $(shell GOWORK=off go list -m)

API_FILE := api/desc/main.api
API_DIR := api

RPC_PROTO ?= rpc/proto/operator_report.proto
RPC_PROTO_PATH := rpc/proto
RPC_DIR := rpc

# Schedule
SCHEDULE_DIR := schedule

# Ent
ENT_DIR := rpc/ent

# The arch of the build | 构建的架构
GOARCH=amd64
DOCKER_PLATFORM=linux/$(GOARCH)

# The repository of docker | Docker 仓库地址
# Docker 开发仓库地址
DOCKER_DEV_REGISTRY_HOST ?= 192.168.10.220:5000# Docker 开发仓库地址
DOCKER_DEV_REPO ?= $(DOCKER_DEV_REGISTRY_HOST)/p9# Docker 开发仓库地址
# Docker 公网仓库地址
DOCKER_TEST_REGISTRY_HOST ?= # Docker 公网仓库地址
DOCKER_TEST_REPO ?= $(DOCKER_TEST_REGISTRY_HOST)/p9# Docker 公网仓库地址
DOCKER_TEST_USERNAME ?= # Docker 公网仓库用户名
DOCKER_TEST_PASSWORD ?= # Docker 公网仓库密码

.PHONY: fmt api rpc gen swagger docker publish-docker build-win build-mac build-linux help

fmt: # Format the codes | 格式化代码
	$(GOFMT) -w $(GOFILES)

api: # Generate API files | 生成 API 的代码
	$(GOCTL) api go --api $(API_FILE) --dir $(API_DIR) --style=$(STYLE)

rpc: # Generate RPC files from proto | 生成 RPC 的代码
	cd $(RPC_PROTO_PATH) && $(GOCTL) rpc protoc operator_report.proto --go_out=../.. --go-grpc_out=../.. --zrpc_out=.. --go_opt=module=$(MODULE) --go-grpc_opt=module=$(MODULE) --module=$(MODULE) -I . --multiple --name-from-filename --style=$(STYLE)

.PHONY: ent
ent: # 生成 Ent 代码
	GOWORK=off $(GO) generate ./$(ENT_DIR)

swagger: # Generate Swagger API documentation | 生成 API Swagger 文档
	mkdir -p api/swagger
	$(GOCTL) api swagger --filename=$(SERVICE_STYLE) --dir=./api/swagger --api=$(API_FILE)
	@echo "Generate Swagger files successfully"

gen: api rpc swagger # Generate all | 生成所有代码

.PHONY: docker
docker: build-linux # Build the docker image | 构建 docker 镜像
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-api -t $(DOCKER_DEV_REPO)/$(SERVICE_DASH)-api:${VERSION} .
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-rpc -t $(DOCKER_DEV_REPO)/$(SERVICE_DASH)-rpc:${VERSION} .
	@echo "Build dev docker successfully"

.PHONY: publish-docker
publish-docker: # Publish docker image | 发布 docker 镜像
	docker push $(DOCKER_DEV_REPO)/$(SERVICE_DASH)-rpc:${VERSION}
	docker push $(DOCKER_DEV_REPO)/$(SERVICE_DASH)-api:${VERSION}
	@echo "Publish dev docker successfully"

# Docker login | 登录公网 Docker Registry ------------------------------------------------------------
.PHONY: docker-test-login
docker-test-login: # 登录公网 Docker Registry
ifndef DOCKER_TEST_REGISTRY_HOST
	$(error DOCKER_TEST_REGISTRY_HOST is required, example: make docker-test-login DOCKER_TEST_REGISTRY_HOST=1.2.3.4:5000 DOCKER_TEST_USERNAME=admin)
endif
	@if [ -z "$(DOCKER_TEST_USERNAME)" ]; then \
		docker login $(DOCKER_TEST_REGISTRY_HOST); \
	elif [ -n "$$DOCKER_TEST_PASSWORD" ]; then \
		echo "$$DOCKER_TEST_PASSWORD" | docker login $(DOCKER_TEST_REGISTRY_HOST) -u $(DOCKER_TEST_USERNAME) --password-stdin; \
	else \
		docker login $(DOCKER_TEST_REGISTRY_HOST) -u $(DOCKER_TEST_USERNAME); \
		@echo "Docker test login successfully"; \
	fi

.PHONY: docker-test
docker-test: build-linux # 构建 RPC 镜像
ifndef DOCKER_TEST_REGISTRY_HOST
	$(error DOCKER_TEST_REGISTRY_HOST is required, example: make docker-test DOCKER_TEST_REGISTRY_HOST=1.2.3.4:5000)
endif
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-api -t $(DOCKER_TEST_REPO)/$(SERVICE_DASH)-api:${VERSION} .
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile-rpc -t $(DOCKER_TEST_REPO)/$(SERVICE_DASH)-rpc:$(VERSION) .
	@echo "Docker test build successfully"

.PHONY: publish-docker-test
publish-docker-test: docker-test-login # 登录公网 Registry 后推送 RPC 镜像
	docker push $(DOCKER_TEST_REPO)/$(SERVICE_DASH)-api:$(VERSION)
	docker push $(DOCKER_TEST_REPO)/$(SERVICE_DASH)-rpc:$(VERSION)
	@echo "Docker test publish successfully"

# Build | 编译 可执行文件 ------------------------------------------------------------
.PHONY: build-win
build-win: # Build project for Windows | 构建Windows下的可执行文件
	env CGO_ENABLED=0 GOOS=windows GOARCH=$(GOARCH) go build -ldflags "$(LDFLAGS)" -trimpath -o $(SERVICE_STYLE)_rpc.exe ./rpc/operator_report.go
	env CGO_ENABLED=0 GOOS=windows GOARCH=$(GOARCH) go build -ldflags "$(LDFLAGS)" -trimpath -o $(SERVICE_STYLE)_api.exe ./api/operator_report.go
	@echo "Build project for Windows successfully"

.PHONY: build-mac
build-mac: # Build project for MacOS | 构建MacOS下的可执行文件
	env CGO_ENABLED=0 GOOS=darwin GOARCH=$(GOARCH) go build -ldflags "$(LDFLAGS)" -trimpath -o $(SERVICE_STYLE)_rpc ./rpc/operator_report.go
	env CGO_ENABLED=0 GOOS=darwin GOARCH=$(GOARCH) go build -ldflags "$(LDFLAGS)" -trimpath -o $(SERVICE_STYLE)_api ./api/operator_report.go
	@echo "Build project for MacOS successfully"

.PHONY: build-linux
build-linux: # Build project for Linux | 构建Linux下的可执行文件
	env CGO_ENABLED=0 GOOS=linux GOARCH=$(GOARCH) go build -ldflags "$(LDFLAGS)" -trimpath -o $(SERVICE_STYLE)_rpc ./rpc/operator_report.go
	env CGO_ENABLED=0 GOOS=linux GOARCH=$(GOARCH) go build -ldflags "$(LDFLAGS)" -trimpath -o $(SERVICE_STYLE)_api ./api/operator_report.go
	@echo "Build project for Linux successfully"

.PHONY: help
help: # Show help | 显示帮助
	@grep -E '^[a-zA-Z0-9 -]+:.*#'  Makefile | sort | while read -r l; do printf "\033[1;32m$$(echo $$l | cut -f 1 -d':')\033[00m:$$(echo $$l | cut -f 2- -d'#')\n"; done
