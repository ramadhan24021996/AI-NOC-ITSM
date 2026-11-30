FROM golang:1.26-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s" -o /app/dashboard_server ./02_program_siap_jalan_apps/server_portal_web

FROM alpine:latest
RUN apk --no-cache add ca-certificates tzdata
WORKDIR /app
COPY --from=builder /app/dashboard_server .
COPY 01_tampilan_web ./01_tampilan_web
COPY 05_infrastruktur_dan_database/config_ai_dan_portal/remote_settings.json ./remote_settings.json
COPY 05_infrastruktur_dan_database/config_ai_dan_portal/ai_config.json* ./ai_config.json
COPY 05_infrastruktur_dan_database/config_ai_dan_portal/local_knowledge_base.json ./local_knowledge_base.json
EXPOSE 9999
CMD ["./dashboard_server"]
