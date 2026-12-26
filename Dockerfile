FROM node:24-bookworm-slim AS web-build
WORKDIR /build/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY web/ ./
RUN npm test && npm run build

FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS go-build
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN CGO_ENABLED=0 go build -trimpath -o /build/phara ./cmd/phara
RUN CGO_ENABLED=0 go build -trimpath -o /build/phara-platform ./cmd/phara-platform
RUN CGO_ENABLED=0 go build -trimpath -o /build/phara-messenger ./cmd/phara-messenger
RUN install -d -m 0750 -o 10001 -g 10001 /build/data && touch /build/data/.phara-volume

FROM scratch
WORKDIR /app
COPY --from=go-build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=go-build /build/phara /usr/local/bin/phara
COPY --from=go-build /build/phara-platform /usr/local/bin/phara-platform
COPY --from=go-build /build/phara-messenger /usr/local/bin/phara-messenger
COPY --from=go-build --chown=10001:10001 /build/data/ /var/lib/phara/
COPY --from=web-build /build/web/dist/ /app/web/dist/
ENV PHARA_ADDR=:8080 PHARA_DATA_DIR=/var/lib/phara
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/phara"]
CMD ["serve"]
