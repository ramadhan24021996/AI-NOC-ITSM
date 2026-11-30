.PHONY: all setup build build-server build-agents up down test clean

BINARY_DIR := build/bin

all: build

setup:
	@chmod +x 06_alat_bantu_operasional/skrip_deploy_dan_pengecekan/bootstrap.sh
	@./06_alat_bantu_operasional/skrip_deploy_dan_pengecekan/bootstrap.sh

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

COMPOSE_FILE := 05_infrastruktur_dan_database/pengaturan_kontainer_docker/docker-compose.yml

up: build-server
	docker compose -f $(COMPOSE_FILE) --env-file .env up -d

down:
	docker compose -f $(COMPOSE_FILE) --env-file .env down

test:
	pytest 07_pengujian_kualitas_tests/tes_unit_fungsi/ -v
	pytest 07_pengujian_kualitas_tests/tes_unit_fungsi/test_phase40b_event_loop_wrapper.py -v

clean:
	rm -rf $(BINARY_DIR)/*
