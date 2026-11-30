.PHONY: all setup build build-server build-agents up down test clean

BINARY_DIR := build/bin

all: build

setup:
	@chmod +x scripts/bootstrap.sh
	@./scripts/bootstrap.sh

build: build-server

build-server:
	@mkdir -p $(BINARY_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o $(BINARY_DIR)/ingestion_server ./02_program_siap_jalan_apps/server_penerima_data_ingestion
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o $(BINARY_DIR)/portal ./02_program_siap_jalan_apps/server_portal_web
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o $(BINARY_DIR)/secure_relay ./02_program_siap_jalan_apps/server_penghubung_aman

build-agents:
	@mkdir -p $(BINARY_DIR)
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o $(BINARY_DIR)/agent.exe ./02_program_siap_jalan_apps/agen_windows_endpoint
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o $(BINARY_DIR)/osi-agent ./02_program_siap_jalan_apps/agen_linux_endpoint

up: build-server
	docker compose up -d

down:
	docker compose down

test:
	PYTHONPATH=.:SERVER/python_ai_core pytest tests/unit/ -v
	PYTHONPATH=SERVER/python_ai_core python3 SERVER/python_ai_core/tests/test_phase40b_event_loop_wrapper.py

clean:
	rm -rf $(BINARY_DIR)/*
