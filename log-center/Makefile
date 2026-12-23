GO ?= go
GOCTL ?= goctl
STYLE := go_zero
VERSION ?= 1.0.0
DOCKER_PLATFORM := linux/amd64

# 仅在 Windows 且存在 Git Bash 时切换到 sh.exe，避免 cmd.exe 执行 [ -z ... ] 报错
ifeq ($(OS),Windows_NT)
	ifneq ($(wildcard C:/Program\ Files/Git/bin/sh.exe),)
		SHELL := C:/Program Files/Git/bin/sh.exe
		.SHELLFLAGS := -c
	endif
endif

# Docker 开发仓库地址
DOCKER_DEV_REGISTRY_HOST ?= 192.168.10.220:5000
DOCKER_DEV_REPO ?= $(DOCKER_DEV_REGISTRY_HOST)/p9

# Docker 公网仓库地址与认证信息
DOCKER_TEST_REGISTRY_HOST ?=
DOCKER_TEST_REPO ?= $(DOCKER_TEST_REGISTRY_HOST)/p9
DOCKER_TEST_USERNAME ?=
DOCKER_TEST_PASSWORD ?=

.PHONY: gen-rpc gen build build-win build-linux test docker publish-docker

gen-rpc:
	$(GOCTL) rpc protoc ./rpc/log_center.proto --style=$(STYLE) --go_out=./rpc/types --go-grpc_out=./rpc/types --zrpc_out=./rpc

gen: gen-rpc

build:
	$(GO) build ./...

build-win:
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 $(GO) build -trimpath -o log_center_rpc.exe ./rpc

build-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -o log_center_rpc ./rpc

test:
	$(GO) test ./...

docker: build-linux
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile -t $(DOCKER_DEV_REPO)/log-center-rpc:$(VERSION) .

publish-docker:
	docker push $(DOCKER_DEV_REPO)/log-center-rpc:$(VERSION)

# 登录公网 Docker Registry
.PHONY: docker-test-login
docker-test-login:
ifeq ($(strip $(DOCKER_TEST_REGISTRY_HOST)),)
	$(error DOCKER_TEST_REGISTRY_HOST is required, example: make docker-test-login DOCKER_TEST_REGISTRY_HOST=1.2.3.4:5000 DOCKER_TEST_USERNAME=admin)
endif
	@if [ -z "$(DOCKER_TEST_USERNAME)" ]; then \
		docker login "$(DOCKER_TEST_REGISTRY_HOST)"; \
	elif [ -n "$$DOCKER_TEST_PASSWORD" ]; then \
		printf '%s\n' "$$DOCKER_TEST_PASSWORD" | docker login "$(DOCKER_TEST_REGISTRY_HOST)" -u "$(DOCKER_TEST_USERNAME)" --password-stdin; \
		echo "Docker test login successfully"; \
	else \
		docker login "$(DOCKER_TEST_REGISTRY_HOST)" -u "$(DOCKER_TEST_USERNAME)"; \
		echo "Docker test login successfully"; \
	fi

# 构建 RPC 镜像
.PHONY: docker-test
docker-test: build-linux
ifeq ($(strip $(DOCKER_TEST_REGISTRY_HOST)),)
	$(error DOCKER_TEST_REGISTRY_HOST is required, example: make docker-test DOCKER_TEST_REGISTRY_HOST=1.2.3.4:5000)
endif
	docker build --platform $(DOCKER_PLATFORM) -f Dockerfile.public -t $(DOCKER_TEST_REPO)/log-center-rpc:$(VERSION) .
	@echo "Docker test build successfully"

# 登录公网 Registry 后推送 RPC 镜像（如需自动先构建，可改为 publish-docker-test: docker-test docker-test-login）
.PHONY: publish-docker-test
publish-docker-test: docker-test-login
	docker push $(DOCKER_TEST_REPO)/log-center-rpc:$(VERSION)
	@echo "Docker test publish successfully"
