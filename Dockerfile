# Stage 1: Build Vite + React frontend
FROM node:22-alpine AS frontend-builder
WORKDIR /app/frontend

COPY frontend/package*.json ./
RUN npm install --no-audit --no-fund

COPY frontend/ ./
RUN npm run build

# Stage 2: Test & build static Go binary with embedded frontend
FROM golang:1.23-alpine AS backend-builder
WORKDIR /app/backend

COPY backend/go.mod ./
COPY backend/ ./
COPY --from=frontend-builder /app/frontend/dist ./web/dist

RUN go test -v ./...
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/clutter .

# Stage 3: Minimal Alpine runtime with ffmpeg (video/HEIC/RAW) & poppler-utils (PDF thumbs)
FROM alpine:3.21
RUN apk add --no-cache ffmpeg poppler-utils ca-certificates tzdata

WORKDIR /app
COPY --from=backend-builder /out/clutter /usr/local/bin/clutter

ENV PORT=8080 \
    DATA_DIR=/data \
    MOUNTS="" \
    CACHE_DIR=/cache \
    CACHE_MAX_MB=512 \
    CACHE_MAX_AGE_DAYS=60 \
    CONFIG_DIR=/config \
    TRASH_DIR="" \
    TRASH_RETENTION_DAYS=30 \
    DELETE_MODE=trash \
    READ_ONLY=false \
    SHOW_HIDDEN=false

VOLUME ["/data", "/cache", "/config", "/trash"]
EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/clutter"]
