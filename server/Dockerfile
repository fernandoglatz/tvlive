# Build from the repository root (the web player needs the TV app in tv/):
#   docker build -f server/Dockerfile .
FROM golang:1.26-alpine AS build
RUN apk --no-cache add tzdata
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ .
RUN CGO_ENABLED=0 go build -trimpath -ldflags '-w -s' -o /tvlive .

FROM scratch
COPY --from=build /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /tvlive /tvlive
# The web player (/watch/): the TV app, served as it is.
COPY tv/index.html tv/icon.png /watch/
COPY tv/src /watch/src
ENV TZ=UTC TVLIVE_LISTEN=:8080 TVLIVE_WATCH_DIR=/watch
EXPOSE 8080
ENTRYPOINT ["/tvlive"]
