FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod main.go settings.go cleanup.go move.go folders.go lock_unix.go keys.go index.html docs.html ./
COPY assets/icon.svg assets/
ARG TARGETARCH
RUN GOARCH=$TARGETARCH CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /aria2-web .

FROM alpine:3.23
RUN apk add --no-cache aria2 ca-certificates && mkdir /downloads /config && chown 1000:1000 /downloads /config
COPY --from=build /aria2-web /usr/local/bin/
USER 1000:1000
EXPOSE 8080
ENV ARIA2_WEB_CONFIG=/config
VOLUME /downloads /config
HEALTHCHECK --interval=20s --timeout=6s --start-period=5s CMD wget -q -O /dev/null http://127.0.0.1:8080/healthz || exit 1
ENTRYPOINT ["aria2-web","-listen=:8080","-dir=/downloads"]
