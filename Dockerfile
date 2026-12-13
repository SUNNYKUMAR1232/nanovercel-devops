FROM python:3.13-alpine AS local-agent
RUN apk add --no-cache docker-cli
COPY backend/machine-agent-worker.py /agent.py
ENV NV_DOCKER_ONLY=true
ENTRYPOINT ["python", "-B", "/agent.py"]

FROM node:26-bookworm-slim AS ui
WORKDIR /ui
COPY frontend/package*.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/ .
RUN npm run build

FROM golang:1.27-bookworm AS api
WORKDIR /api
COPY backend/go.* ./
RUN go mod download
COPY backend/ .
RUN CGO_ENABLED=0 go build -trimpath -o /nanovercel .

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl git && rm -rf /var/lib/apt/lists/* && mkdir /var/lib/nanovercel && chown 10001:10001 /var/lib/nanovercel
COPY --from=api /nanovercel /usr/local/bin/nanovercel
COPY --from=ui /ui/dist /srv/ui
ENV NANOVERCEL_WEB_DIR=/srv/ui NANOVERCEL_ADDR=:9090 HOME=/var/lib/nanovercel NANOVERCEL_REMOTE_ONLY=true
USER 10001:10001
EXPOSE 9090
HEALTHCHECK --interval=15s --timeout=4s --start-period=5s CMD curl -fsS http://127.0.0.1:9090/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/nanovercel"]
