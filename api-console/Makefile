ROOT := $(abspath $(dir $(lastword $(MAKEFILE_LIST))))
export PATH := $(HOME)/go/bin:/usr/local/go/bin:$(HOME)/.nvm/versions/node/v22.15.0/bin:$(PATH)

.PHONY: all-dev all-stop backend-dev frontend-dev build backend-build frontend-build ensure-air stop-python help release

help:
	@echo "make all-dev       同时启动 Go 后端(air) 和 Vite 前端，Ctrl-C 一起停"
	@echo "make all-stop      停止 make all-dev 启动的前端和后端"
	@echo "make backend-dev   只启动后端热更新 (127.0.0.1:8765)"
	@echo "make frontend-dev  只启动前端热更新 (127.0.0.1:5173)"
	@echo "make build         构建前端产物和后端二进制"
	@echo "make stop-python   停止旧的 Python server.py（若仍占 8765）"
	@echo "make release       构建发布版：前端 embed 进 Go，输出 Windows/mac/Linux 可执行文件到 release/"

ensure-air:
	@command -v air >/dev/null || go install github.com/air-verse/air@latest

stop-python:
	@if [[ -x "$(ROOT)/stop.sh" ]]; then "$(ROOT)/stop.sh"; else true; fi

all-dev: ensure-air stop-python
	@bash "$(ROOT)/scripts/dev.sh"

all-stop:
	@bash "$(ROOT)/scripts/stop-dev.sh"

backend-dev: ensure-air stop-python
	@cd "$(ROOT)/backend" && air -c .air.toml -- -host 127.0.0.1 -port 8765 -root "$(ROOT)"

frontend-dev:
	@cd "$(ROOT)/frontend" && npm run dev -- --host 127.0.0.1 --port 5173

frontend-build:
	@cd "$(ROOT)/frontend" && npm run build

backend-build:
	@mkdir -p "$(ROOT)/backend/bin"
	@cd "$(ROOT)/backend" && go build -o "$(ROOT)/backend/bin/jxb-api" .

build: frontend-build backend-build
	@echo "前端产物: frontend/dist  后端: backend/bin/jxb-api"

release:
	@bash "$(ROOT)/scripts/release.sh"
