# The web app and the server are built on the build machine's own CPU, so an
# image for another CPU needs no emulation.
FROM --platform=$BUILDPLATFORM node:24-alpine@sha256:0b019592717d952c939500c73f855a8441f7b6d0b9ad4b4cdcaf086c7de477c4 AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Not alpine: with git, the binary knows its version.
FROM --platform=$BUILDPLATFORM golang:1.27.5@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist web/dist
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/leasegate ./cmd/leasegate

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/leasegate /usr/local/bin/leasegate
# Inside a container "this computer only" would reach nobody. Publish the port
# on 127.0.0.1 of the host: it has no HTTPS.
ENV LEASEGATE_MONITOR_LISTEN=0.0.0.0:9464
EXPOSE 8080 9464
HEALTHCHECK --interval=10s --timeout=6s CMD ["leasegate", "health"]
ENTRYPOINT ["leasegate"]
