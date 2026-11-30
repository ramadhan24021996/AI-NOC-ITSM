FROM golang:1.26-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s" -o /app/telegram_bot_listener ./02_program_siap_jalan_apps/bot_notifikasi_telegram

FROM alpine:latest
RUN apk --no-cache add ca-certificates
WORKDIR /app
COPY --from=builder /app/telegram_bot_listener .
CMD ["./telegram_bot_listener"]
