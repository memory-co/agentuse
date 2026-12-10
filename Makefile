.PHONY: build web dist proxy-dist release test e2e vet fmt run

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/memory-co/agentuse/internal/version.Version=$(VERSION)
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64
SERVER_PLATFORMS := $(PLATFORMS)

# 两个独立前端分别构建到各自 dist，嵌入 client 和 server 二进制
web:
	cd client/frontend && npm ci && npm run build
	cd server/frontend && npm ci && npm run build

# 本机构建 Client、Server 和独立设备端口代理
build: web
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/agentuse ./client/cmd/agentuse
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/agentuse-server ./server/cmd/agentuse-server
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/agentuse-proxy ./agentuse-proxy

# 交叉编译各平台的 agentuse 到 dist/,服务的 setup.sh 从这里下载
dist:
	@mkdir -p dist
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		echo "build dist/agentuse-$$os-$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -ldflags "$(LDFLAGS)" -o dist/agentuse-$$os-$$arch ./client/cmd/agentuse || exit 1; \
	done

proxy-dist:
	@mkdir -p dist
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		echo "build dist/agentuse-proxy-$$os-$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -ldflags "$(LDFLAGS)" -o dist/agentuse-proxy-$$os-$$arch ./agentuse-proxy || exit 1; \
	done

# 发布制品:dist/ 下各平台二进制 + SHA256SUMS
release: dist proxy-dist web
	@for p in $(SERVER_PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; \
		echo "build dist/agentuse-server-$$os-$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -ldflags "$(LDFLAGS)" -o dist/agentuse-server-$$os-$$arch ./server/cmd/agentuse-server || exit 1; \
	done
	cd dist && sha256sum agentuse-* > SHA256SUMS

run: build dist
	bin/agentuse-server start -dist dist

# 单元测试：跟着代码放在各个包里,-short 跳过 test/e2e
test:
	go test -short ./...

# e2e:test/e2e 下每个场景一个包，编好二进制再跑;只跑一个场景: make e2e E2E=install
E2E ?= ...
e2e:
	go test -count=1 -v ./test/e2e/$(E2E)

vet:
	go vet ./...

fmt:
	gofmt -w .
